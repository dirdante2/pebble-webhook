package store

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"pebble-webhook/internal/openai"
	"strings"
	"time"
)

// System: die Datenbank system.db (Klartext) – Nutzer, Anmeldung, Zugänge und Systemwerte. Inhalte der Nutzer
// liegen nie hier, sondern verschlüsselt in users/<id>/daten.db.
type System struct{ DB *sql.DB }

const systemSchema = `
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT 'user',
  webauthn_id TEXT NOT NULL UNIQUE,
  key_id TEXT NOT NULL DEFAULT '',
  key_wrap TEXT NOT NULL DEFAULT '',
  locked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  last_login_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS passkeys (
  id TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL,
  name TEXT NOT NULL,
  credential TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS passkeys_user ON passkeys(user_id);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL,
  passkey_id TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS enroll_tokens (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL,
  purpose TEXT NOT NULL DEFAULT 'geraet',
  name TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS user_tokens (
  id TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL,
  kind TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  label TEXT NOT NULL DEFAULT '',
  client_id TEXT NOT NULL DEFAULT '',
  grant_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS user_tokens_user ON user_tokens(user_id, kind);
CREATE TABLE IF NOT EXISTS kv (k TEXT PRIMARY KEY, v TEXT NOT NULL);
`

// sysMigrations: Schritte für system.db nach demselben Stand wie migrations (Index i hebt von i auf i+1); nil =
// in diesem Schritt ändert sich system.db nicht.
var sysMigrations = map[int]func(*sql.Tx) error{
	1:  func(tx *sql.Tx) error { _, err := tx.Exec(systemSchema); return err }, // Stand 2 (3.0.0)
	10: sysForeignKeyStep,                                                      // Stand 11 (5.0.0): echte Fremdschlüssel (Anmeldung und Zugänge → Nutzer)
}

// Rollen.
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// Zwecke eines Einmal-Links.
const (
	EnrollDevice = "geraet"    // weiteres Gerät eines Nutzers
	EnrollInvite = "einladung" // neuer Nutzer (vom Admin eingeladen)
)

// Arten von Zugängen je Nutzer (nur der Hash steht in user_tokens).
const (
	TokenHook         = "hook"
	TokenAPI          = "api"
	TokenAgent        = "agent" // Agent auf einem Server des Nutzers (nur Agent-Strom und -Ereignisse)
	TokenICal         = "ical"
	TokenOAuthAccess  = "oauth_access"
	TokenOAuthRefresh = "oauth_refresh"
)

// OpenSystem öffnet (oder legt an) system.db und bringt sie auf SchemaVersion.
func OpenSystem(path string) (*System, error) {
	db, err := openSQLite(path, nil, false)
	if err != nil {
		return nil, err
	}
	if err := quickCheck(db); err != nil {
		db.Close()
		return nil, err
	}
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		db.Close()
		return nil, err
	}
	if v > SchemaVersion {
		db.Close()
		return nil, fmt.Errorf("system.db hat Schema %d, diese Version kennt nur %d – zurück nur über ein Backup", v, SchemaVersion)
	}
	for ; v < SchemaVersion; v++ {
		if err := migrateStep(db, v, sysMigrations[v]); err != nil {
			db.Close()
			return nil, fmt.Errorf("system.db Schema %d: %w", v+1, err)
		}
	}
	// Protokoll der KI-Anfragen: kommt ohne neuen Schema-Stand dazu (nur Anlegen, ältere Versionen stört die Tabelle nicht).
	if _, err := db.Exec(aiRequestsSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("system.db ai_requests: %w", err)
	}
	// Channel, Prompt-Kennung und Entscheidungsantwort (ab 4.11): bei Bestand nachziehen, ältere Versionen stören
	// die Spalten nicht (INSERT nennt seine Spalten). area/purpose bleiben nur für Altzeilen gefüllt.
	for _, col := range []string{"channel", "prompt", "answer"} {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('ai_requests') WHERE name = ?`, col).Scan(&n)
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE ai_requests ADD COLUMN ` + col + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				db.Close()
				return nil, fmt.Errorf("system.db ai_requests %s: %w", col, err)
			}
		}
	}
	s := &System{DB: db}
	if err := s.carryOverSpent(); err != nil {
		db.Close()
		return nil, fmt.Errorf("system.db KI-Kosten übernehmen: %w", err)
	}
	return s, nil
}

func (s *System) Close() error { return s.DB.Close() }

func (s *System) Get(k string) (string, error) { return kvGet(s.DB, k) }
func (s *System) Set(k, v string) error        { return kvSet(s.DB, k, v) }

// Settings: Einstellungen des Systems (OpenAI, Adresse, Updates …).
func (s *System) Settings() (map[string]string, error)        { return kvSettings(s.DB) }
func (s *System) SaveSettings(values map[string]string) error { return kvSaveSettings(s.DB, values) }

// --- KI-Anfragen: eine Zeile je gelungener Anfrage, egal wofür (Auswertung, Lernlauf, Transkription, Bild …) ---

// ai_requests ist die einzige Quelle für Verbrauch und Kosten je Anbieter: rohe Tokens ein/aus, Suchen, Sekunden,
// Bilder und die Kosten nach den Preisen, die bei der Anfrage galten. NULL = für diese Anfrage nicht bekannt.
const aiRequestsSchema = `
CREATE TABLE IF NOT EXISTS ai_requests (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at INTEGER NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  area TEXT NOT NULL,
  purpose TEXT NOT NULL DEFAULT '',
  entry_id TEXT NOT NULL,
  provider TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  tokens_in INTEGER,
  tokens_out INTEGER,
  searches INTEGER NOT NULL DEFAULT 0,
  seconds REAL,
  images INTEGER NOT NULL DEFAULT 0,
  cost_usd REAL,
  ref TEXT NOT NULL DEFAULT '',
  channel TEXT NOT NULL DEFAULT '',
  prompt TEXT NOT NULL DEFAULT '',
  answer TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS ai_requests_entry ON ai_requests(entry_id, at);
CREATE INDEX IF NOT EXISTS ai_requests_ref ON ai_requests(ref);
CREATE INDEX IF NOT EXISTS ai_requests_user ON ai_requests(user_id, at);
`

// AIPurposeCarry: Zeile, die eine frühere Monatssumme ohne Einzelanfragen fortführt (Tokens unbekannt).
const AIPurposeCarry = "uebertrag"

// carryOverSpent übernimmt die früheren Monatssummen (kv „ki-kosten:<Monat>:<Eintrag>“) je als eine Zeile zum
// Monatsersten und entfernt sie – ai_requests ist danach die einzige Quelle.
func (s *System) carryOverSpent() error {
	rows, err := s.DB.Query(`SELECT k, CAST(v AS REAL) FROM kv WHERE k LIKE 'ki-kosten:%'`)
	if err != nil {
		return err
	}
	type old struct {
		key string
		usd float64
	}
	var olds []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.key, &o.usd); err != nil {
			rows.Close()
			return err
		}
		olds = append(olds, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(olds) == 0 {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, o := range olds {
		parts := strings.SplitN(o.key, ":", 3)
		month, err := time.ParseInLocation("2006-01", parts[1], time.Local)
		if len(parts) != 3 || err != nil {
			continue // unlesbarer Schlüssel bleibt stehen
		}
		if o.usd > 0 {
			if _, err := tx.Exec(`INSERT INTO ai_requests (at, area, purpose, entry_id, cost_usd) VALUES (?,?,?,?,?)`,
				month.UnixMilli(), "", AIPurposeCarry, parts[2], o.usd); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`DELETE FROM kv WHERE k = ?`, o.key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func monthStart() int64 {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).UnixMilli()
}

// Spent: Kosten des Eintrags im laufenden Monat (USD).
func (s *System) Spent(id string) float64 {
	var v sql.NullFloat64
	s.DB.QueryRow(`SELECT SUM(cost_usd) FROM ai_requests WHERE entry_id = ? AND at >= ?`, id, monthStart()).Scan(&v)
	return v.Float64
}

// Record hält eine Anfrage fest (area/purpose bleiben leer – sie gehören zu Altzeilen bis 4.10).
func (s *System) Record(u openai.Usage) {
	if _, err := s.DB.Exec(`INSERT INTO ai_requests (at, user_id, area, purpose, entry_id, provider, model, tokens_in, tokens_out,
		searches, seconds, images, cost_usd, ref, channel, prompt, answer) VALUES (?,?,'','',?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		Now(), u.UserID, u.EntryID, u.Provider, u.Model, u.TokensIn, u.TokensOut, u.Searches, u.Seconds, u.Images, u.Cost, u.Ref,
		u.Channel, u.Prompt, u.Answer); err != nil {
		log.Printf("KI-Anfrage nicht festgehalten (%s): %v", u.EntryID, err)
	}
}

// AIRequest: eine Zeile des Protokolls. Channel/Prompt sind bei Altzeilen (bis 4.10) aus area/purpose übernommen;
// die Abbildung alter Bereiche auf Channels macht die App (config.LegacyAreaChannel). Tokens nil = nicht bekannt.
type AIRequest struct {
	ID                  int64
	At                  int64
	UserID              int64
	Channel, Prompt     string // Prompt: Kennung der Registry; Altzeilen: früherer Zweck (purpose)
	Legacy              bool   // Altzeile ohne Channel/Prompt-Spalten (Channel trägt den früheren Bereich)
	EntryID             string
	Provider, Model     string
	TokensIn, TokensOut *int
	Searches            int
	Seconds             *float64
	Images              int
	Cost                *float64
	Answer              string // Entscheidungsanfragen: kompaktes JSON der Antworten
	Ref                 string
}

func (s *System) aiRequests(where string, args ...any) ([]AIRequest, error) {
	rows, err := s.DB.Query(`SELECT id, at, user_id, channel, prompt, area, purpose, entry_id, provider, model,
		tokens_in, tokens_out, searches, seconds, images, cost_usd, answer, ref FROM ai_requests WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AIRequest
	for rows.Next() {
		var u AIRequest
		var area, purpose string
		var in, o sql.NullInt64
		var sec, cost sql.NullFloat64
		if err := rows.Scan(&u.ID, &u.At, &u.UserID, &u.Channel, &u.Prompt, &area, &purpose, &u.EntryID, &u.Provider, &u.Model,
			&in, &o, &u.Searches, &sec, &u.Images, &cost, &u.Answer, &u.Ref); err != nil {
			return nil, err
		}
		if u.Channel == "" && u.Prompt == "" {
			u.Channel, u.Prompt, u.Legacy = area, purpose, true
		}
		if in.Valid {
			v := int(in.Int64)
			u.TokensIn = &v
		}
		if o.Valid {
			v := int(o.Int64)
			u.TokensOut = &v
		}
		if sec.Valid {
			u.Seconds = &sec.Float64
		}
		if cost.Valid {
			u.Cost = &cost.Float64
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// AIRequestsByRef: die einzelnen Anfragen eines Auftrags (Notiz, Planungsrunde), älteste zuerst.
func (s *System) AIRequestsByRef(userID int64, ref string) ([]AIRequest, error) {
	return s.aiRequests(`user_id = ? AND ref = ?`, userID, ref)
}

// AIRequestsByRefs: die Anfragen mehrerer Aufträge (Planung: alle Runden), älteste zuerst.
func (s *System) AIRequestsByRefs(userID int64, refs []string) ([]AIRequest, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	args := []any{userID}
	marks := make([]string, len(refs))
	for i, r := range refs {
		marks[i], args = "?", append(args, r)
	}
	return s.aiRequests(`user_id = ? AND ref IN (`+strings.Join(marks, ",")+`)`, args...)
}

// AIRequestsSince: alle Anfragen eines Nutzers seit since (ms); userID 0 = alle Nutzer. Die Kostenauswertung
// gruppiert daraus je Channel, Prompt und Modell.
func (s *System) AIRequestsSince(userID, since int64) ([]AIRequest, error) {
	if userID == 0 {
		return s.aiRequests(`at >= ?`, since)
	}
	return s.aiRequests(`user_id = ? AND at >= ?`, userID, since)
}

// --- Nutzer ---

type User struct {
	ID          int64
	Name        string
	Role        string
	WebAuthnID  string
	KeyID       string
	KeyWrap     string
	LockedAt    int64
	CreatedAt   int64
	LastLoginAt int64
}

func (u *User) Admin() bool { return u.Role == RoleAdmin }

const userCols = `id, name, role, webauthn_id, key_id, key_wrap, locked_at, created_at, last_login_at`

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	var u User
	err := sc.Scan(&u.ID, &u.Name, &u.Role, &u.WebAuthnID, &u.KeyID, &u.KeyWrap, &u.LockedAt, &u.CreatedAt, &u.LastLoginAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

func (s *System) Users() ([]*User, error) {
	rows, err := s.DB.Query(`SELECT ` + userCols + ` FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *System) User(id int64) (*User, error) {
	return scanUser(s.DB.QueryRow(`SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *System) UserByWebAuthnID(wid string) (*User, error) {
	return scanUser(s.DB.QueryRow(`SELECT `+userCols+` FROM users WHERE webauthn_id = ?`, wid))
}

// AddUser legt einen Nutzer an (id 0 = nächste freie) und liefert die Id.
func (s *System) AddUser(u *User) (int64, error) {
	if u.Role != RoleAdmin {
		u.Role = RoleUser
	}
	id := u.ID
	if id <= 0 {
		// Nie eine früher vergebene Id wiederverwenden: Zugänge eines gelöschten Nutzers (z. B. OAuth-Freigaben)
		// dürfen nie auf einen neuen Nutzer zeigen.
		var top int64
		if err := s.DB.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM users`).Scan(&top); err != nil {
			return 0, err
		}
		id = max(top, s.highestUserID()) + 1
	}
	if _, err := s.DB.Exec(`INSERT INTO users (id, name, role, webauthn_id, key_id, key_wrap, created_at) VALUES (?,?,?,?,?,?,?)`,
		id, u.Name, u.Role, u.WebAuthnID, u.KeyID, u.KeyWrap, Now()); err != nil {
		return 0, err
	}
	u.ID = id
	s.noteUserID(id)
	if u.KeyWrap != "" {
		s.noteCodeSince(id)
	}
	return id, nil
}

// codeSincePrefix: kv „code_seit:<id>“ – wann der Wiederherstellungscode des Nutzers zuletzt entstand (ms).
const codeSincePrefix = "code_seit:"

func (s *System) noteCodeSince(id int64) {
	kvSet(s.DB, codeSincePrefix+fmt.Sprint(id), fmt.Sprint(Now()))
}

// CodeSince liefert, seit wann der Wiederherstellungscode des Nutzers gilt (ms). Codes von vor dem Merken
// tragen das Anlagedatum des Nutzers.
func (s *System) CodeSince(u *User) int64 {
	v, _ := kvGet(s.DB, codeSincePrefix+fmt.Sprint(u.ID))
	var at int64
	fmt.Sscan(v, &at)
	if at > 0 {
		return at
	}
	return u.CreatedAt
}

const userIDMaxKey = "nutzer_id_max"

// highestUserID: höchste je vergebene Nutzer-Id (auch gelöschter Nutzer).
func (s *System) highestUserID() int64 {
	v, _ := kvGet(s.DB, userIDMaxKey)
	var n int64
	fmt.Sscan(v, &n)
	return n
}

func (s *System) noteUserID(id int64) {
	if id > s.highestUserID() {
		kvSet(s.DB, userIDMaxKey, fmt.Sprint(id))
	}
}

func (s *System) SetUserName(id int64, name string) error {
	_, err := s.DB.Exec(`UPDATE users SET name = ? WHERE id = ?`, name, id)
	return err
}

func (s *System) SetUserRole(id int64, role string) error {
	if role != RoleAdmin && role != RoleUser {
		return fmt.Errorf("Rolle %q unbekannt", role)
	}
	_, err := s.DB.Exec(`UPDATE users SET role = ? WHERE id = ?`, role, id)
	return err
}

func (s *System) SetUserLocked(id int64, locked bool) error {
	at := int64(0)
	if locked {
		at = Now()
	}
	_, err := s.DB.Exec(`UPDATE users SET locked_at = ? WHERE id = ?`, at, id)
	return err
}

func (s *System) SetUserKey(id int64, keyID, wrap string) error {
	if _, err := s.DB.Exec(`UPDATE users SET key_id = ?, key_wrap = ? WHERE id = ?`, keyID, wrap, id); err != nil {
		return err
	}
	s.noteCodeSince(id)
	return nil
}

// DeleteUser entfernt den Nutzer samt Anmeldung und Zugängen aus system.db (Dateien löscht der Aufrufer).
func (s *System) DeleteUser(id int64) error {
	s.noteUserID(id)
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Sitzungen, Passkeys, Einmal-Links und Zugänge gehen per Fremdschlüssel mit (ON DELETE CASCADE).
	if _, err := tx.Exec(`DELETE FROM users WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM kv WHERE k = ?`, codeSincePrefix+fmt.Sprint(id)); err != nil {
		return err
	}
	return tx.Commit()
}

// Admins: Zahl der nicht gesperrten Administratoren (der letzte bleibt geschützt).
func (s *System) Admins() (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE role = ? AND locked_at = 0`, RoleAdmin).Scan(&n)
	return n, err
}

// --- Anmeldung ---

type Passkey struct {
	ID         string
	UserID     int64
	Name       string
	Credential string // JSON von webauthn.Credential
	CreatedAt  int64
	LastUsedAt int64
}

// Passkeys eines Nutzers.
func (s *System) Passkeys(uid int64) ([]Passkey, error) {
	rows, err := s.DB.Query(`SELECT id, user_id, name, credential, created_at, last_used_at FROM passkeys WHERE user_id = ? ORDER BY created_at`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Passkey
	for rows.Next() {
		var p Passkey
		if err := rows.Scan(&p.ID, &p.UserID, &p.Name, &p.Credential, &p.CreatedAt, &p.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AnyPasskey: gibt es überhaupt ein Gerät (eingerichtet)?
func (s *System) AnyPasskey() (bool, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM passkeys`).Scan(&n)
	return n > 0, err
}

func (s *System) AddPasskey(p Passkey) error {
	_, err := s.DB.Exec(`INSERT INTO passkeys (id, user_id, name, credential, created_at) VALUES (?,?,?,?,?)`,
		p.ID, p.UserID, p.Name, p.Credential, Now())
	return err
}

func (s *System) UpdatePasskey(uid int64, id, credential string) error {
	_, err := s.DB.Exec(`UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ? AND user_id = ?`, credential, Now(), id, uid)
	if err == nil {
		s.DB.Exec(`UPDATE users SET last_login_at = ? WHERE id = ?`, Now(), uid)
	}
	return err
}

// DeletePasskey entfernt ein Gerät des Nutzers samt seinen Sitzungen; ErrNotFound, wenn es nicht seins ist.
func (s *System) DeletePasskey(uid int64, id string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM passkeys WHERE id = ? AND user_id = ?`, id, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE passkey_id = ? AND user_id = ?`, id, uid); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *System) NewSession(uid int64, passkeyID string, ttl time.Duration) (string, error) {
	token := NewID() + NewID()
	_, err := s.DB.Exec(`INSERT INTO sessions (token_hash, user_id, passkey_id, created_at, expires_at) VALUES (?,?,?,?,?)`,
		Hash(token), uid, passkeyID, Now(), time.Now().Add(ttl).UnixMilli())
	return token, err
}

// Session prüft eine Sitzung und liefert Nutzer und Passkey; verlängert gleitend.
func (s *System) Session(token string, ttl time.Duration) (uid int64, passkeyID string, ok bool) {
	if token == "" {
		return 0, "", false
	}
	var exp int64
	if err := s.DB.QueryRow(`SELECT user_id, passkey_id, expires_at FROM sessions WHERE token_hash = ?`, Hash(token)).
		Scan(&uid, &passkeyID, &exp); err != nil {
		return 0, "", false
	}
	if exp < Now() {
		return 0, "", false
	}
	if next := time.Now().Add(ttl).UnixMilli(); next-exp > int64(time.Hour/time.Millisecond) {
		s.DB.Exec(`UPDATE sessions SET expires_at = ? WHERE token_hash = ?`, next, Hash(token))
	}
	return uid, passkeyID, true
}

// SessionCreated: Zeitpunkt der Anmeldung einer Sitzung (0 = unbekannt).
func (s *System) SessionCreated(token string) int64 {
	var at int64
	s.DB.QueryRow(`SELECT created_at FROM sessions WHERE token_hash = ?`, Hash(token)).Scan(&at)
	return at
}

// DeleteUserSessions meldet einen Nutzer auf allen Geräten ab (z. B. beim Sperren).
func (s *System) DeleteUserSessions(uid int64) error {
	_, err := s.DB.Exec(`DELETE FROM sessions WHERE user_id = ?`, uid)
	return err
}

func (s *System) DeleteSession(token string) error {
	_, err := s.DB.Exec(`DELETE FROM sessions WHERE token_hash = ?`, Hash(token))
	return err
}

// Enroll: ein gültiger Einmal-Link.
type Enroll struct {
	UserID  int64
	Purpose string
	Name    string
	Role    string
}

// NewEnrollToken: Einmal-Link für ein weiteres Gerät (uid) oder eine Einladung (uid 0, Name und Rolle des neuen Nutzers).
func (s *System) NewEnrollToken(e Enroll, ttl time.Duration) (string, error) {
	s.DB.Exec(`DELETE FROM enroll_tokens WHERE expires_at < ?`, Now())
	if e.Purpose == "" {
		e.Purpose = EnrollDevice
	}
	token := NewID() + NewID()
	_, err := s.DB.Exec(`INSERT INTO enroll_tokens (token_hash, user_id, purpose, name, role, expires_at) VALUES (?,?,?,?,?,?)`,
		Hash(token), RefNr(e.UserID), e.Purpose, e.Name, e.Role, time.Now().Add(ttl).UnixMilli())
	return token, err
}

func (s *System) EnrollToken(token string) (*Enroll, bool) {
	var e Enroll
	var exp int64
	if err := s.DB.QueryRow(`SELECT COALESCE(user_id, 0), purpose, name, role, expires_at FROM enroll_tokens WHERE token_hash = ?`, Hash(token)).
		Scan(&e.UserID, &e.Purpose, &e.Name, &e.Role, &exp); err != nil || exp < Now() {
		return nil, false
	}
	return &e, true
}

// Invite: eine offene Einladung (Id = Anfang des Token-Hashs; der Link selbst ist nicht mehr lesbar).
type Invite struct {
	ID        string
	Name      string
	Role      string
	ExpiresAt int64
}

const inviteIDLen = 16

// Invites: offene, gültige Einladungen, älteste zuerst.
func (s *System) Invites() ([]Invite, error) {
	rows, err := s.DB.Query(`SELECT token_hash, name, role, expires_at FROM enroll_tokens WHERE purpose = ? AND expires_at >= ? ORDER BY expires_at`,
		EnrollInvite, Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		var i Invite
		var h string
		if err := rows.Scan(&h, &i.Name, &i.Role, &i.ExpiresAt); err != nil {
			return nil, err
		}
		i.ID = h[:inviteIDLen]
		out = append(out, i)
	}
	return out, rows.Err()
}

// inviteHash: voller Hash zur Id einer offenen Einladung.
func (s *System) inviteHash(id string) (string, bool) {
	if len(id) != inviteIDLen {
		return "", false
	}
	var h string
	err := s.DB.QueryRow(`SELECT token_hash FROM enroll_tokens WHERE purpose = ? AND expires_at >= ? AND substr(token_hash, 1, ?) = ?`,
		EnrollInvite, Now(), inviteIDLen, id).Scan(&h)
	return h, err == nil
}

// Invite liefert eine offene Einladung.
func (s *System) Invite(id string) (*Invite, bool) {
	h, ok := s.inviteHash(id)
	if !ok {
		return nil, false
	}
	i := Invite{ID: id}
	if err := s.DB.QueryRow(`SELECT name, role, expires_at FROM enroll_tokens WHERE token_hash = ?`, h).Scan(&i.Name, &i.Role, &i.ExpiresAt); err != nil {
		return nil, false
	}
	return &i, true
}

// DeleteInvite widerruft eine Einladung.
func (s *System) DeleteInvite(id string) bool {
	h, ok := s.inviteHash(id)
	if !ok {
		return false
	}
	res, err := s.DB.Exec(`DELETE FROM enroll_tokens WHERE token_hash = ?`, h)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// RotateInvite tauscht eine Einladung gegen einen neuen Einmal-Link (gleicher Name, Rolle, Ablauf); der alte Link
// gilt danach nicht mehr. So bekommt, wer den Kurz-Code eingibt, einen Link, ohne dass der alte lesbar sein muss.
func (s *System) RotateInvite(id string) (string, bool) {
	h, ok := s.inviteHash(id)
	if !ok {
		return "", false
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return "", false
	}
	defer tx.Rollback()
	var e Enroll
	var exp int64
	if err := tx.QueryRow(`SELECT COALESCE(user_id, 0), purpose, name, role, expires_at FROM enroll_tokens WHERE token_hash = ?`, h).
		Scan(&e.UserID, &e.Purpose, &e.Name, &e.Role, &exp); err != nil {
		return "", false
	}
	if res, err := tx.Exec(`DELETE FROM enroll_tokens WHERE token_hash = ?`, h); err != nil {
		return "", false
	} else if n, _ := res.RowsAffected(); n != 1 {
		return "", false
	}
	token := NewID() + NewID()
	if _, err := tx.Exec(`INSERT INTO enroll_tokens (token_hash, user_id, purpose, name, role, expires_at) VALUES (?,?,?,?,?,?)`,
		Hash(token), RefNr(e.UserID), e.Purpose, e.Name, e.Role, exp); err != nil {
		return "", false
	}
	return token, tx.Commit() == nil
}

// UseEnrollToken verbraucht einen Einmal-Link; false, wenn er nicht (mehr) gilt.
func (s *System) UseEnrollToken(token string) bool {
	res, err := s.DB.Exec(`DELETE FROM enroll_tokens WHERE token_hash = ? AND expires_at >= ?`, Hash(token), Now())
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// --- Zugänge je Nutzer (Hook, API, Kalender, OAuth) ---

type UserToken struct {
	ID         string
	UserID     int64
	Kind       string
	Label      string
	ClientID   string
	GrantID    string
	CreatedAt  int64
	LastUsedAt int64
	ExpiresAt  int64
}

// AddToken speichert den Hash eines Zugangs (tokenHash = Hash(Klartext)).
func (s *System) AddToken(t UserToken, tokenHash string) error {
	if t.ID == "" {
		t.ID = NewID()
	}
	_, err := s.DB.Exec(`INSERT INTO user_tokens (id, user_id, kind, token_hash, label, client_id, grant_id, created_at, expires_at)
		VALUES (?,?,?,?,?,?,?,?,?)`, t.ID, t.UserID, t.Kind, tokenHash, t.Label, t.ClientID, t.GrantID, Now(), t.ExpiresAt)
	return err
}

// TokenUser löst einen Zugang der Art kind zum Nutzer auf (abgelaufene zählen nicht) und vermerkt die Nutzung.
func (s *System) TokenUser(kind, token string) (*UserToken, bool) {
	if token == "" {
		return nil, false
	}
	var t UserToken
	err := s.DB.QueryRow(`SELECT id, user_id, kind, label, client_id, grant_id, created_at, last_used_at, expires_at
		FROM user_tokens WHERE token_hash = ? AND kind = ?`, Hash(token), kind).
		Scan(&t.ID, &t.UserID, &t.Kind, &t.Label, &t.ClientID, &t.GrantID, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt)
	if err != nil || (t.ExpiresAt > 0 && t.ExpiresAt < Now()) {
		return nil, false
	}
	if Now()-t.LastUsedAt > 60_000 {
		s.DB.Exec(`UPDATE user_tokens SET last_used_at = ? WHERE id = ?`, Now(), t.ID)
	}
	return &t, true
}

// Tokens eines Nutzers je Art (ohne Hash).
func (s *System) Tokens(uid int64, kinds ...string) ([]UserToken, error) {
	q := `SELECT id, user_id, kind, label, client_id, grant_id, created_at, last_used_at, expires_at FROM user_tokens WHERE user_id = ?`
	args := []any{uid}
	if len(kinds) > 0 {
		q += ` AND kind IN (?` + strings.Repeat(",?", len(kinds)-1) + `)`
		for _, k := range kinds {
			args = append(args, k)
		}
	}
	rows, err := s.DB.Query(q+` ORDER BY created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserToken
	for rows.Next() {
		var t UserToken
		if err := rows.Scan(&t.ID, &t.UserID, &t.Kind, &t.Label, &t.ClientID, &t.GrantID, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteTokens entfernt Zugänge eines Nutzers je Art (z. B. neuer Kalender-Link).
func (s *System) DeleteTokens(uid int64, kind string) error {
	_, err := s.DB.Exec(`DELETE FROM user_tokens WHERE user_id = ? AND kind = ?`, uid, kind)
	return err
}

// DeleteToken entfernt einen Zugang des Nutzers über seine Id; false = gibt es nicht (oder gehört einem anderen).
func (s *System) DeleteToken(uid int64, kind, id string) (bool, error) {
	res, err := s.DB.Exec(`DELETE FROM user_tokens WHERE user_id = ? AND kind = ? AND id = ?`, uid, kind, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteGrant entfernt alle Zugänge einer OAuth-Freigabe des Nutzers.
func (s *System) DeleteGrant(uid int64, grantID string) error {
	_, err := s.DB.Exec(`DELETE FROM user_tokens WHERE user_id = ? AND grant_id = ?`, uid, grantID)
	return err
}

// DeleteTokenByHash entfernt einen einzelnen Zugang (z. B. verbrauchtes OAuth-Erneuerungs-Token).
func (s *System) DeleteTokenByHash(tokenHash string) error {
	_, err := s.DB.Exec(`DELETE FROM user_tokens WHERE token_hash = ?`, tokenHash)
	return err
}

// PurgeExpiredTokens räumt abgelaufene Zugänge auf.
func (s *System) PurgeExpiredTokens() error {
	_, err := s.DB.Exec(`DELETE FROM user_tokens WHERE expires_at > 0 AND expires_at < ?`, Now())
	return err
}

// Snapshot: in sich stimmige Kopie von system.db (Klartext; enthält nur Hashes und öffentliche Schlüssel der Nutzer).
func (s *System) Snapshot(path string) error {
	_, err := s.DB.Exec(`VACUUM INTO ?`, snapshotURI(path, nil))
	return err
}
