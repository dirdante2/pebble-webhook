package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"pebble-webhook/internal/schluessel"
	"pebble-webhook/internal/store"
)

// Neue Adresse (anderer Domainname, z. B. nach dem Einspielen eines Backups auf einem neuen Server): Passkeys gelten
// nur für die Adresse, unter der sie angelegt wurden. Der Dienst merkt sich die Adresse (kv „passkey_adresse“) und
// seit wann sie gilt; wer seitdem keinen Passkey angelegt hat, braucht einen neuen:
// 1. Admin ohne gültigen Passkey: auf der Anmeldeseite mit seinem Wiederherstellungscode → Einmal-Link → Passkey
//    (fehlt seine Schlüsseldatei, wird sie dabei gleich wieder geschrieben).
// 2. Übrige Nutzer: stehen auf der Nutzerseite mit Fehler; der Admin zeigt je Nutzer einen 6-stelligen Code (kein neuer
//    Nutzer). Beim Anlegen des Passkeys fragt die Seite den Wiederherstellungscode ab, falls der Schlüssel fehlt.

const (
	addressKV      = "passkey_adresse"
	addressSinceKV = "passkey_adresse_seit"
)

// checkAddress (beim Start): Adresse vermerken; geändert → ab jetzt brauchen alle einen neuen Passkey.
func (s *System) checkAddress() {
	host := s.Cfg.Host()
	old, _ := s.DB.Get(addressKV)
	switch {
	case old == "":
		s.DB.Set(addressKV, host)
	case old != host:
		s.DB.Set(addressKV, host)
		s.DB.Set(addressSinceKV, strconv.FormatInt(store.Now(), 10))
		logf("Neue Adresse %s (vorher %s): Passkeys müssen neu angelegt werden", host, old)
	}
}

func (s *System) addressSince() int64 {
	v, _ := s.DB.Get(addressSinceKV)
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

// needsPasskey: Nach einem Adresswechsel hat der Nutzer noch keinen Passkey für die neue Adresse.
func (s *System) needsPasskey(uid int64) bool {
	since := s.addressSince()
	if since == 0 {
		return false
	}
	keys, err := s.DB.Passkeys(uid)
	if err != nil {
		return false
	}
	for _, k := range keys {
		if k.CreatedAt >= since {
			return false
		}
	}
	return true
}

// adminNeedsPasskey: Kein Admin kann sich anmelden – dann gilt der Weg über den Wiederherstellungscode.
func (s *System) adminNeedsPasskey() bool {
	if s.addressSince() == 0 {
		return false
	}
	users, _ := s.DB.Users()
	for _, u := range users {
		if u.Admin() && u.LockedAt == 0 && !s.needsPasskey(u.ID) {
			return false
		}
	}
	return true
}

// Anmeldung mit Code nennt erst den Kontonamen; die Seite zeigt dann das Datum seines Codes. Unbekannte Namen
// (und Nicht-Admins) bekommen ein Scheindatum, je Name immer dasselbe – so verrät die Antwort nicht, ob es das Konto
// gibt. Fehlversuche sammelt kv „codeanmeldung_fehl“; Admins sehen sie auf der Statusseite.
const (
	recoverySaltKV  = "codeanmeldung_salz"
	recoveryFailsKV = "codeanmeldung_fehl"
	fakeSpread      = 60 * 24 * time.Hour // Scheindatum: ± 2 Monate um das Anlagedatum des ersten Nutzers
)

// recoveryAdmins: Admins mit diesem Namen, die den Weg über den Code brauchen.
func (s *System) recoveryAdmins(name string) []*store.User {
	name = strings.TrimSpace(name)
	users, _ := s.DB.Users()
	var out []*store.User
	for _, u := range users {
		if u.Admin() && u.LockedAt == 0 && u.KeyWrap != "" && name != "" && strings.EqualFold(strings.TrimSpace(u.Name), name) && s.needsPasskey(u.ID) {
			out = append(out, u)
		}
	}
	return out
}

// fakeCodeSince: Scheindatum je Name aus einem einmal zufällig gesetzten Salz, nie in der Zukunft.
func (s *System) fakeCodeSince(name string) int64 {
	salt, _ := s.DB.Get(recoverySaltKV)
	if salt == "" {
		salt = store.NewID()
		s.DB.Set(recoverySaltKV, salt)
	}
	var base int64
	if users, _ := s.DB.Users(); len(users) > 0 {
		base = users[0].CreatedAt
	}
	return fakeSince(salt, name, base, store.Now())
}

func fakeSince(salt, name string, base, now int64) int64 {
	m := hmac.New(sha256.New, []byte(salt))
	m.Write([]byte(strings.ToLower(strings.TrimSpace(name))))
	spread := fakeSpread.Milliseconds()
	at := base - spread + int64(binary.BigEndian.Uint64(m.Sum(nil))%uint64(2*spread+1))
	if at > now {
		at = 2*base - at // an base gespiegelt: fest je Name, nie in der Zukunft
	}
	return min(at, now)
}

// recoveryFails: gesammelte Fehlversuche bis „Gesehen“.
type recoveryFails struct {
	Count int      `json:"anzahl"`
	Names []string `json:"namen"`
	Last  int64    `json:"zuletzt"`
}

func (s *System) recoveryFails() recoveryFails {
	var f recoveryFails
	if v, _ := s.DB.Get(recoveryFailsKV); v != "" {
		json.Unmarshal([]byte(v), &f)
	}
	return f
}

func (s *System) noteRecoveryFail(name string) {
	s.recoveryMu.Lock()
	defer s.recoveryMu.Unlock()
	f := s.recoveryFails()
	f.Count++
	f.Last = store.Now()
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40])
	}
	if !slices.Contains(f.Names, name) && len(f.Names) < 20 {
		f.Names = append(f.Names, name)
	}
	b, _ := json.Marshal(f)
	s.DB.Set(recoveryFailsKV, string(b))
	logf("Anmeldung mit Wiederherstellungscode fehlgeschlagen (Name %q, %d. Versuch)", name, f.Count)
}

// handleRecoveryFailsSeen: Admin hat die Fehlversuche gesehen.
func (s *System) handleRecoveryFailsSeen(w http.ResponseWriter, r *http.Request) {
	s.recoveryMu.Lock()
	s.DB.Set(recoveryFailsKV, "")
	s.recoveryMu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

// handleRecoveryDate: Datum des Codes zum Kontonamen (echt oder Schein).
func (s *System) handleRecoveryDate(w http.ResponseWriter, r *http.Request) {
	if !s.allow("codedatum:"+s.clientIP(r), 10) {
		writeErr(w, http.StatusTooManyRequests, "limit", "Zu viele Versuche")
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if readJSON(r, &in) != nil || strings.TrimSpace(in.Name) == "" {
		writeErr(w, 400, "ungueltig", "Kontoname fehlt")
		return
	}
	if !s.adminNeedsPasskey() {
		writeErr(w, http.StatusForbidden, "nicht_noetig", "Anmelden mit Passkey – der Admin lädt Nutzer mit Code neu ein")
		return
	}
	at := s.fakeCodeSince(in.Name)
	if us := s.recoveryAdmins(in.Name); len(us) > 0 {
		at = s.DB.CodeSince(us[0])
	}
	writeJSON(w, 200, map[string]any{"code_seit": at})
}

// handleRecoveryLogin: Admin ohne Passkey für die neue Adresse meldet sich mit Kontoname und Wiederherstellungscode
// und bekommt einen Einmal-Link für den Passkey. Nur solange kein Admin einen gültigen Passkey hat.
func (s *System) handleRecoveryLogin(w http.ResponseWriter, r *http.Request) {
	if !s.allow("codeanmeldung:"+s.clientIP(r), 5) {
		writeErr(w, http.StatusTooManyRequests, "limit", "Zu viele Versuche")
		return
	}
	var in struct {
		Name string `json:"name"`
		Code string `json:"code"`
	}
	if readJSON(r, &in) != nil || strings.TrimSpace(in.Code) == "" || strings.TrimSpace(in.Name) == "" {
		writeErr(w, 400, "ungueltig", "Kontoname oder Code fehlt")
		return
	}
	if !s.adminNeedsPasskey() {
		writeErr(w, http.StatusForbidden, "nicht_noetig", "Anmelden mit Passkey – der Admin lädt Nutzer mit Code neu ein")
		return
	}
	for _, u := range s.recoveryAdmins(in.Name) {
		dek, err := schluessel.Unwrap(in.Code, u.KeyWrap, u.ID)
		if err != nil || dek.ID() != u.KeyID {
			continue
		}
		if err := s.restoreUserKey(u, dek); err != nil {
			writeErr(w, 500, "schluessel", err.Error())
			return
		}
		token, err := s.DB.NewEnrollToken(store.Enroll{UserID: u.ID, Purpose: store.EnrollDevice}, enrollTTL)
		if err != nil {
			writeErr(w, 500, "speicher", "Einrichtung nicht möglich")
			return
		}
		logf("Neue Adresse: Nutzer %d per Wiederherstellungscode zum neuen Passkey", u.ID)
		writeJSON(w, 200, map[string]any{"token": token})
		return
	}
	s.noteRecoveryFail(in.Name)
	writeErr(w, http.StatusForbidden, "code", "Kontoname oder Code falsch")
}

// restoreUserKey: Schlüsseldatei eines Nutzers aus seinem Code schreiben (falls sie fehlt), Daten öffnen und – ist
// der Systemschlüssel an ihn gebunden – diesen mit zurückholen.
func (s *System) restoreUserKey(u *store.User, dek schluessel.DEK) error {
	s.lifeMu.Lock()
	defer s.lifeMu.Unlock()
	if a, _ := s.app(u.ID); a != nil {
		return nil
	}
	if old, err := schluessel.Read(s.Cfg.KeyDir, u.ID, ""); err == nil && old != dek {
		return fmt.Errorf("für Nutzer %d liegt ein anderer Schlüssel", u.ID)
	} else if err != nil {
		if _, statErr := os.Stat(schluessel.Path(s.Cfg.KeyDir, u.ID)); statErr == nil {
			return err
		}
		if err := schluessel.Write(s.Cfg.KeyDir, u.ID, dek); err != nil {
			return err
		}
	}
	if _, err := s.openUser(u); err != nil {
		return err
	}
	s.recoverSystemKeyWith(u.ID, dek)
	return nil
}

// Admin: Code für den neuen Passkey eines bestehenden Nutzers (derselbe Kurz-Code wie für Geräte und Einladungen).
func renewKey(uid int64) string { return fmt.Sprintf("neu:%d", uid) }

func (s *System) handleRenewCode(w http.ResponseWriter, r *http.Request) {
	u, ok := s.pathUser(w, r)
	if !ok {
		return
	}
	s.codeNew(w, renewKey(u.ID), &codeEntry{owner: sessionUID(r), uid: u.ID})
}
func (s *System) handleRenewCodeKeep(w http.ResponseWriter, r *http.Request) {
	s.codeKeep(w, renewKey(pathID(r)), sessionUID(r))
}
func (s *System) handleRenewCodeDrop(w http.ResponseWriter, r *http.Request) {
	s.codeDrop(w, renewKey(pathID(r)), sessionUID(r))
}

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}
