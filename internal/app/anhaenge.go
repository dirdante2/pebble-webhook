package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"pebble-webhook/internal/i18n"
	"pebble-webhook/internal/schluessel"
	"pebble-webhook/internal/store"
)

// Anhänge (Nutzervorgabe 01.12.2026): beliebige Dateien (PDF, Word, …) bis ANHANG_MAX_MB an einer Notiz. Abgelegt wie
// Bilder: verschlüsselt unter MEDIA_DIR/<id>/anhaenge/JJJJ/MM/<JJJJMM>-<32 hex>.enc, verzeichnet in der Auswertung
// (Dictation.Anhaenge, bleibt bei Neuauswertungen). Die Notiz zeigt sie als Links (neues Fenster); hochladen, umbenennen
// und löschen auf der eigenen Seite „Anhänge“ bzw. per MCP. Verwaiste Dateien räumt der tägliche Lauf weg.

// Attachment: ein Anhang einer Notiz.
type Attachment struct {
	Datei   string `json:"datei"`   // Name der Datei in der Ablage (attachNameRe)
	Name    string `json:"name"`    // Anzeigename mit Endung, z. B. „Angebot.pdf“
	Typ     string `json:"typ"`     // MIME-Typ
	Groesse int64  `json:"groesse"` // Bytes
	Zeit    int64  `json:"zeit"`    // angehängt (ms)
	Quelle  string `json:"quelle,omitempty"`
}

const maxAttachments = 50 // je Notiz

var attachNameRe = regexp.MustCompile(`^(\d{4})(\d{2})-[0-9a-f]{32}$`)

// attachRoot: Ablage der Anhänge dieses Nutzers.
func (a *App) attachRoot() string { return filepath.Join(a.mediaRoot(), "anhaenge") }

// attachPath: Ort einer Anhangdatei; "" bei ungültigem Namen.
func (a *App) attachPath(datei string) string {
	m := attachNameRe.FindStringSubmatch(datei)
	if m == nil {
		return ""
	}
	return filepath.Join(a.attachRoot(), m[1], m[2], datei+schluessel.AudioExt)
}

// cleanAttachName: Anzeigename ohne Pfad und Steuerzeichen, höchstens 120 Zeichen (Endung bleibt).
func cleanAttachName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(strings.Trim(name, ". "))
	if r := []rune(name); len(r) > 120 {
		ext := []rune(filepath.Ext(name))
		if len(ext) > 10 {
			ext = nil
		}
		name = string(r[:120-len(ext)]) + string(ext)
	}
	return name
}

// attachType: MIME-Typ aus der Endung, sonst aus dem Inhalt.
func attachType(name string, data []byte) string {
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); t != "" {
		return t
	}
	return http.DetectContentType(data)
}

// attachServe: wie die Datei ausgeliefert wird. Nur unbedenkliche Arten öffnen im Browser (PDF, Bilder, Text, Audio,
// Video); alles andere (auch HTML und SVG) kommt als Download – sonst liefe fremdes Skript unter der Adresse der Web-App.
func attachServe(typ string, data []byte) (ctype string, inline, sandbox bool) {
	base, _, _ := mime.ParseMediaType(typ)
	switch {
	case base == "application/pdf" && bytes.HasPrefix(data, []byte("%PDF")):
		return "application/pdf", true, false // Chromes PDF-Ansicht läuft nicht in einer Sandbox-CSP
	case imageKind(data) != "":
		return imageMime("." + imageKind(data)), true, true
	case (base == "text/plain" || base == "text/csv" || base == "text/markdown") && utf8.Valid(data):
		return "text/plain; charset=utf-8", true, true
	case strings.HasPrefix(base, "audio/") || strings.HasPrefix(base, "video/"):
		return base, true, true
	case base == "" || strings.Contains(base, "html") || strings.Contains(base, "xml") || strings.Contains(base, "javascript"):
		return "application/octet-stream", false, true
	}
	return base, false, true
}

// noteForEdit: fertig ausgewertete Notiz (keine Planungsrunde, nicht in Arbeit, nicht im Papierkorb) mit Auswertung.
func (a *App) noteForEdit(j *store.Job) (*Dictation, error) {
	if j.Mode != "diktat" || j.PlanningID != "" || j.DeletedAt != 0 {
		return nil, a.Errorf("#%d ist keine Notiz, die sich so bearbeiten lässt", j.Nr)
	}
	if j.State != store.StateDone || j.Failed {
		return nil, a.Errorf("#%d wird noch verarbeitet – später erneut versuchen", j.Nr)
	}
	d := parseDictation(j.Result)
	if d == nil {
		return nil, a.Errorf("#%d ist keine Notiz, die sich so bearbeiten lässt", j.Nr)
	}
	return d, nil
}

// changeAttachments liest die Notiz frisch, lässt change die Auswertung ändern und speichert (ohne KI).
func (a *App) changeAttachments(jobID string, change func(j *store.Job, d *Dictation) error) error {
	a.attachMu.Lock()
	defer a.attachMu.Unlock()
	j, err := a.DB.Job(jobID)
	if err != nil {
		return a.Errorf("Notiz nicht gefunden")
	}
	d, err := a.noteForEdit(j)
	if err != nil {
		return err
	}
	if err := change(j, d); err != nil {
		return err
	}
	if err := a.mcpSaveNote(j, d); err != nil {
		return a.Errorf("Datenbankfehler")
	}
	return nil
}

// addAttachment legt data verschlüsselt ab und hängt die Datei an die Notiz.
func (a *App) addAttachment(jobID, name string, data []byte, source string) (*Attachment, error) {
	name = cleanAttachName(name)
	if name == "" {
		return nil, a.Errorf("Kein Dateiname angegeben")
	}
	if len(data) == 0 {
		return nil, a.Errorf("Die Datei „%s“ ist leer", name)
	}
	if int64(len(data)) > a.Cfg.AttachMaxBytes {
		return nil, a.Errorf("„%s“ ist zu groß (höchstens %d MB)", name, a.Cfg.AttachMaxBytes>>20)
	}
	var att *Attachment
	err := a.changeAttachments(jobID, func(j *store.Job, d *Dictation) error {
		if len(d.Anhaenge) >= maxAttachments {
			return a.Errorf("#%d hat schon %d Anhänge (höchstens %d)", j.Nr, len(d.Anhaenge), maxAttachments)
		}
		b := make([]byte, 16)
		rand.Read(b)
		datei := time.Now().Format("200601") + "-" + hex.EncodeToString(b)
		if err := a.writeSealed(a.attachPath(datei), datei, data); err != nil {
			logf("Anhang speichern: %v", err)
			return a.Errorf("Datei konnte nicht gespeichert werden")
		}
		att = &Attachment{Datei: datei, Name: name, Typ: attachType(name, data), Groesse: int64(len(data)), Zeit: store.Now(), Quelle: source}
		d.Anhaenge = append(d.Anhaenge, *att)
		return nil
	})
	if err != nil {
		if att != nil {
			os.Remove(a.attachPath(att.Datei))
		}
		return nil, err
	}
	return att, nil
}

// renameAttachment gibt einem Anhang einen neuen Anzeigenamen.
func (a *App) renameAttachment(jobID, datei, name string) (*Attachment, error) {
	name = cleanAttachName(name)
	if name == "" {
		return nil, a.Errorf("Kein Dateiname angegeben")
	}
	var att *Attachment
	err := a.changeAttachments(jobID, func(j *store.Job, d *Dictation) error {
		i := slices.IndexFunc(d.Anhaenge, func(x Attachment) bool { return x.Datei == datei })
		if i < 0 {
			return a.Errorf("Anhang %s gibt es an #%d nicht", datei, j.Nr)
		}
		d.Anhaenge[i].Name = name
		att = &d.Anhaenge[i]
		return nil
	})
	return att, err
}

// deleteAttachments nimmt die Anhänge von der Notiz und löscht ihre Dateien.
func (a *App) deleteAttachments(jobID string, dateien []string) ([]Attachment, error) {
	var gone []Attachment
	err := a.changeAttachments(jobID, func(j *store.Job, d *Dictation) error {
		for _, datei := range dateien {
			i := slices.IndexFunc(d.Anhaenge, func(x Attachment) bool { return x.Datei == strings.TrimSpace(datei) })
			if i < 0 {
				return a.Errorf("Anhang %s gibt es an #%d nicht", datei, j.Nr)
			}
			gone = append(gone, d.Anhaenge[i])
			d.Anhaenge = slices.Delete(d.Anhaenge, i, i+1)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, x := range gone {
		if p := a.attachPath(x.Datei); p != "" {
			os.Remove(p)
		}
	}
	return gone, nil
}

// readAttachment liest und entschlüsselt eine Anhangdatei.
func (a *App) readAttachment(datei string) ([]byte, time.Time, error) {
	path := a.attachPath(datei)
	if path == "" {
		return nil, time.Time{}, fs.ErrNotExist
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	if a.audioKey == nil {
		return data, st.ModTime(), nil
	}
	data, err = schluessel.OpenAudio(a.audioKey, datei, data)
	return data, st.ModTime(), err
}

// jobAttachment: Anhang datei der Notiz id (auch im Papierkorb, zum Ansehen).
func (a *App) jobAttachment(id, datei string) (*store.Job, *Attachment) {
	j, err := a.DB.Job(id)
	if err != nil {
		return nil, nil
	}
	d := parseDictation(j.Result)
	if d == nil {
		return j, nil
	}
	for i := range d.Anhaenge {
		if d.Anhaenge[i].Datei == datei {
			return j, &d.Anhaenge[i]
		}
	}
	return j, nil
}

// handleAttachment liefert einen Anhang aus: unbedenkliche Arten im Browser, sonst als Download.
func (a *App) handleAttachment(w http.ResponseWriter, r *http.Request) {
	_, att := a.jobAttachment(r.PathValue("id"), r.PathValue("datei"))
	if att == nil {
		writeErr(w, 404, "fehlt", "Anhang nicht gefunden")
		return
	}
	data, mod, err := a.readAttachment(att.Datei)
	if err != nil {
		writeErr(w, 404, "fehlt", "Anhang nicht gefunden")
		return
	}
	ctype, inline, sandbox := attachServe(att.Typ, data)
	disp := "attachment"
	if inline && r.URL.Query().Get("download") == "" {
		disp = "inline"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": att.Name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if sandbox {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	}
	w.Header().Set("Cache-Control", "private, max-age=604800, immutable")
	http.ServeContent(w, r, "", mod, bytes.NewReader(data))
}

// handleAttachmentUpload: POST /api/eintraege/{id}/anhaenge, multipart mit einem oder mehreren Feldern „datei“.
func (a *App) handleAttachmentUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, a.Cfg.AttachMaxBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, 400, "ungueltig", "Keine Datei gesendet")
		return
	}
	var added []*Attachment
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeErr(w, 413, "zu-gross", i18n.Tf("Datei zu groß (höchstens %d MB)", a.Cfg.AttachMaxBytes>>20))
			return
		}
		if part.FormName() != "datei" || part.FileName() == "" {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, a.Cfg.AttachMaxBytes+1))
		if err != nil {
			writeErr(w, 413, "zu-gross", i18n.Tf("Datei zu groß (höchstens %d MB)", a.Cfg.AttachMaxBytes>>20))
			return
		}
		att, err := a.addAttachment(id, part.FileName(), data, "")
		if err != nil {
			writeErr(w, 400, "ungueltig", err.Error())
			return
		}
		added = append(added, att)
	}
	if len(added) == 0 {
		writeErr(w, 400, "ungueltig", "Keine Datei gesendet")
		return
	}
	writeJSON(w, 200, map[string]any{"anhaenge": added})
}

// handleAttachmentRename: PUT /api/eintraege/{id}/anhaenge/{datei} mit {name}.
func (a *App) handleAttachmentRename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if readJSON(r, &in) != nil {
		writeErr(w, 400, "ungueltig", "Anfrage nicht lesbar")
		return
	}
	att, err := a.renameAttachment(r.PathValue("id"), r.PathValue("datei"), in.Name)
	if err != nil {
		writeErr(w, 400, "ungueltig", err.Error())
		return
	}
	writeJSON(w, 200, att)
}

// handleAttachmentDelete: DELETE /api/eintraege/{id}/anhaenge/{datei}.
func (a *App) handleAttachmentDelete(w http.ResponseWriter, r *http.Request) {
	if _, err := a.deleteAttachments(r.PathValue("id"), []string{r.PathValue("datei")}); err != nil {
		writeErr(w, 400, "ungueltig", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// fetchAttachment lädt eine Datei von einer öffentlichen Adresse (Schutz wie bei Bildern, publicHTTP).
func (a *App) fetchAttachment(raw string) (name string, data []byte, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", nil, a.Errorf("Ungültige Adresse")
	}
	c := *publicHTTP
	c.Timeout = 3 * time.Minute
	req, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		return "", nil, a.Errorf("Ungültige Adresse")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; pebble-webhook)")
	resp, err := c.Do(req)
	if err != nil {
		return "", nil, a.Errorf("Datei nicht ladbar: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", nil, a.Errorf("Datei nicht ladbar (HTTP %d)", resp.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, a.Cfg.AttachMaxBytes+1))
	if err != nil {
		return "", nil, a.Errorf("Datei nicht ladbar: %v", err)
	}
	if _, p, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil && p["filename"] != "" {
		name = p["filename"]
	} else if base, err := url.PathUnescape(filepath.Base(u.Path)); err == nil && base != "/" && base != "." {
		name = base
	}
	return name, data, nil
}

// cleanAttachments löscht Anhangdateien, auf die keine Notiz mehr zeigt (auch nicht im Papierkorb); junge bleiben.
func (a *App) cleanAttachments() {
	texts, err := a.DB.AttachmentTexts()
	if err != nil {
		logf("Anhänge aufräumen: %v", err)
		return
	}
	refs := map[string]bool{}
	for _, t := range texts {
		for _, m := range attachRefRe.FindAllStringSubmatch(t, -1) {
			refs[m[1]] = true
		}
	}
	removed := 0
	filepath.WalkDir(a.attachRoot(), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if refs[strings.TrimSuffix(d.Name(), schluessel.AudioExt)] {
			return nil
		}
		if fi, err := d.Info(); err != nil || time.Since(fi.ModTime()) < imageOrphanMinAge {
			return nil
		}
		if os.Remove(p) == nil {
			removed++
		}
		return nil
	})
	if removed > 0 {
		logf("Anhänge aufräumen: %d Dateien ohne Notiz gelöscht", removed)
	}
}

var attachRefRe = regexp.MustCompile(`"datei":"([^"]+)"`)

// fileSize: „830 KB“, „2,4 MB“.
func fileSize(n int64) string {
	switch {
	case n >= 1<<20:
		return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(1<<20)), ".", i18n.T(","), 1)
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// writeAttachments: Abschnitt „Anhänge“ (Name, Art, Größe) für Joplin und notiz_lesen.
func writeAttachments(b *strings.Builder, list []Attachment) {
	if len(list) == 0 {
		return
	}
	b.WriteString(i18n.T("## Anhänge\n\n"))
	for _, x := range list {
		fmt.Fprintf(b, "- %s (%s, %s) [%s]\n", x.Name, x.Typ, fileSize(x.Groesse), x.Datei)
	}
	b.WriteString("\n")
}
