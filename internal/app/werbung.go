package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"pebble-webhook/internal/schluessel"
	"pebble-webhook/internal/store"
)

// Verworfene Werbe-Mails (4.11.0, Nutzer 30.11.2026): Werbung wird keine Notiz, bleibt aber 7 Tage nachvollziehbar und
// lässt sich „doch importieren“. Nur flüchtig: je Nutzer eine verschlüsselte Datei im Laufzeitverzeichnis
// (systemd RuntimeDirectory, tmpfs) – übersteht Dienst-Neustart und Deploy, ist nach einem Reboot weg.

const adKeepDays = 7

// adMail: eine verworfene Mail mit allem, was zum Importieren nötig ist.
type adMail struct {
	MessageID  string     `json:"id"`
	Sender     string     `json:"absender"`
	Subject    string     `json:"betreff"`
	ReceivedAt int64      `json:"eingang"`
	DroppedAt  int64      `json:"verworfen"`
	Transcript string     `json:"text"`
	Check      *mailCheck `json:"pruefung,omitempty"`
}

var adMu sync.Mutex

// adDir: Laufzeitverzeichnis (systemd setzt RUNTIME_DIRECTORY); ohne systemd (Docker, Entwicklung) das Temp-Verzeichnis.
func adDir() string {
	if d := os.Getenv("RUNTIME_DIRECTORY"); d != "" {
		return d
	}
	return filepath.Join(os.TempDir(), "pebble-webhook")
}

func (a *App) adFile() string { return filepath.Join(adDir(), fmt.Sprintf("werbung-%d.enc", a.UserID)) }

// adLoad liest die Liste (ohne Abgelaufene). Fehlt die Datei: leer. Unlesbar (z. B. neuer Schlüssel): leer, gemeldet.
func (a *App) adLoad() ([]adMail, error) {
	raw, err := os.ReadFile(a.adFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if a.audioKey != nil {
		if raw, err = schluessel.OpenAudio(a.audioKey, filepath.Base(a.adFile()), raw); err != nil {
			return nil, err
		}
	}
	var list []adMail
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	limit := store.Now() - adKeepDays*24*3600_000
	keep := list[:0]
	for _, m := range list {
		if m.DroppedAt >= limit {
			keep = append(keep, m)
		}
	}
	return keep, nil
}

func (a *App) adSave(list []adMail) error {
	if len(list) == 0 {
		err := os.Remove(a.adFile())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if a.audioKey != nil {
		if data, err = schluessel.SealAudio(a.audioKey, filepath.Base(a.adFile()), data); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(adDir(), 0o700); err != nil {
		return err
	}
	tmp := a.adFile() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.adFile())
}

// adKeep merkt eine verworfene Mail vor (vor dem Löschen ihres Eintrags).
func (a *App) adKeep(j *store.Job, m *store.Mail) error {
	adMu.Lock()
	defer adMu.Unlock()
	list, err := a.adLoad()
	if err != nil {
		logf("Werbe-Mails: alte Liste unlesbar, beginne neu: %v", err)
		list = nil
	}
	e := adMail{MessageID: m.MessageID, Sender: m.Sender, Subject: m.Subject, ReceivedAt: m.ReceivedAt, DroppedAt: store.Now(), Transcript: j.Transcript}
	if d := parseDictation(j.Result); d != nil {
		e.Check = d.Mail
	}
	return a.adSave(append(list, e))
}

// adPrune löscht Abgelaufene auch ohne Aufruf der Liste (Aufräumlauf des Workers).
func (a *App) adPrune() {
	adMu.Lock()
	defer adMu.Unlock()
	if _, err := os.Stat(a.adFile()); err != nil {
		return
	}
	list, err := a.adLoad()
	if err != nil {
		logf("Werbe-Mails: unlesbar, verworfen: %v", err)
		os.Remove(a.adFile())
		return
	}
	if err := a.adSave(list); err != nil {
		logf("Werbe-Mails aufräumen: %v", err)
	}
}

// handleAdMails: GET /api/mail/werbung – verworfene Werbe-Mails der letzten 7 Tage, neueste zuerst (ohne Volltext).
func (a *App) handleAdMails(w http.ResponseWriter, r *http.Request) {
	adMu.Lock()
	list, err := a.adLoad()
	adMu.Unlock()
	if err != nil {
		writeErr(w, 500, "speicher", a.T("Zwischenspeicher der Werbe-Mails unlesbar")+": "+err.Error())
		return
	}
	sort.Slice(list, func(i, k int) bool { return list[i].ReceivedAt > list[k].ReceivedAt })
	out := make([]map[string]any, 0, len(list))
	for _, m := range list {
		out = append(out, map[string]any{"id": m.MessageID, "absender": m.Sender, "betreff": m.Subject, "eingang": m.ReceivedAt,
			"verworfen": m.DroppedAt, "bis": m.DroppedAt + adKeepDays*24*3600_000, "vorschau": store.Preview(firstLine(m.Transcript), 160)})
	}
	writeJSON(w, 200, map[string]any{"mails": out, "tage": adKeepDays})
}

// handleAdImport: POST /api/mail/werbung/{id}/importieren – die Mail doch als Notiz übernehmen. Die Vorprüfung
// (Auszug, Gefahr) bleibt, die Einordnung als Werbung entfällt; danach wie jede Mail (Sendung oder Notiz).
func (a *App) handleAdImport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	adMu.Lock()
	defer adMu.Unlock()
	list, err := a.adLoad()
	if err != nil {
		writeErr(w, 500, "speicher", a.T("Zwischenspeicher der Werbe-Mails unlesbar")+": "+err.Error())
		return
	}
	idx := -1
	for i, m := range list {
		if m.MessageID == id {
			idx = i
		}
	}
	if idx < 0 {
		writeErr(w, 404, "fehlt", a.T("Mail nicht mehr im Zwischenspeicher"))
		return
	}
	m := list[idx]
	at := m.ReceivedAt
	if at == 0 {
		at = store.Now()
	}
	j := &store.Job{ID: store.NewID(), DeliveryID: "mail-" + m.MessageID + "-" + fmt.Sprint(time.Now().Unix()), Source: "mail", Trigger: "mail",
		Mode: "diktat", ReceivedAt: at, RecordedAt: at, State: store.StateNew, Transcript: m.Transcript, TranscriptSource: "mail"}
	if m.Check != nil {
		mc := *m.Check
		mc.Art, mc.ArtSicher = "", 0 // nicht wieder als Werbung verwerfen
		data, _ := json.Marshal(&Dictation{Mail: &mc})
		j.Result = string(data)
	}
	if _, err := a.DB.InsertJob(j); err != nil {
		writeErr(w, 500, "speicher", "Datenbankfehler")
		return
	}
	if err := a.DB.SetMailJob(m.MessageID, j.ID, "neu"); err != nil {
		logf("Werbe-Mail %s: Mail-Vermerk: %v", m.MessageID, err)
	}
	if err := a.adSave(append(list[:idx:idx], list[idx+1:]...)); err != nil {
		logf("Werbe-Mails speichern: %v", err)
	}
	a.changed(j.ID)
	a.Wake()
	writeJSON(w, 200, map[string]any{"ok": true, "id": j.ID})
}
