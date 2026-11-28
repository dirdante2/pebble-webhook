package app

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pebble-webhook/internal/schluessel"
	"pebble-webhook/internal/store"
)

// Audiodateien ohne Eintrag: nach dem Wiederherstellen eines älteren Backups (oder von Hand kopiert) liegen in
// MEDIA_DIR/<id>/audio Aufnahmen, die die Datenbank nicht kennt. Die Prüfung vergleicht nur Pfad und Dateiname (= Id des
// Auftrags) mit der Datenbank, ohne die Dateien zu lesen: beim Start, täglich und auf der Statusseite.
// „Importieren“ legt je Datei einen neuen Eintrag an (Eingang = Zeitpunkt der Datei), der wie eine neue
// Aufnahme transkribiert und von der KI ausgewertet wird.

type orphanAudio struct {
	Path  string `json:"datei"` // relativ zum Audio-Ordner des Nutzers
	Mode  string `json:"modus"` // diktat | planung (aus dem Unterordner; ältere Dateien ohne Unterordner: diktat)
	Web   bool   `json:"web"`   // in der Web-App aufgenommen (Dateiname <id>-web), zählt nicht zum Ring
	Size  int64  `json:"groesse"`
	MTime int64  `json:"zeit"`
}

var (
	orphanMu   sync.Mutex
	orphanList = map[int64][]orphanAudio{} // je Nutzer
	jobIDRe    = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// webMark: Zusatz im Dateinamen von Aufnahmen aus der Web-App (<id>-web.<ext>). Sie zählen nicht zum Ring;
// am Zusatz erkennt der Reimport das auch ohne Datenbank.
const webMark = "-web"

// Dateinamen der Aufnahmen: <JJJJMMTT-HHMMSS>_<id>[-web].<ext>[.enc] – Zeit der Aufnahme (Ortszeit), sekundengenau.
// Ältere Dateien (<id>…) benennt sortAudio beim Start um. Der ganze Dateiname ist Teil der Verschlüsselung (AAD),
// so bleiben die Dateien auch für ältere Versionen lesbar; beim Umbenennen wird neu versiegelt.
const (
	audioStampLayout = "20060102-150405"
	audioStampSep    = "_"
)

var audioStampRe = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}_`)

// audioTime: Zeitpunkt der Aufnahme (sonst Eingang, sonst jetzt) in Ortszeit.
func audioTime(j *store.Job) time.Time {
	switch {
	case j.RecordedAt > 0:
		return time.UnixMilli(j.RecordedAt)
	case j.ReceivedAt > 0:
		return time.UnixMilli(j.ReceivedAt)
	}
	return time.Now()
}

// audioFileName: Soll-Name einer Aufnahme aus ihrem Eintrag und dem bisherigen Namen (Endung, .enc).
func audioFileName(j *store.Job, cur string, web bool) string {
	plain := plainName(cur)
	name := audioTime(j).Format(audioStampLayout) + audioStampSep + j.ID
	if web {
		name += webMark
	}
	name += filepath.Ext(plain)
	if strings.HasSuffix(cur, schluessel.AudioExt) {
		name += schluessel.AudioExt
	}
	return name
}

// plainName: Dateiname einer Aufnahme ohne die Endung der Verschlüsselung (<id>.m4a.enc → <id>.m4a).
func plainName(name string) string {
	return strings.TrimSuffix(filepath.Base(name), schluessel.AudioExt)
}

// audioIDOf: Eintrags-Id aus dem Dateinamen einer Aufnahme und ob sie aus der Web-App stammt.
func audioIDOf(name string) (id string, web bool) {
	name = plainName(name)
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if loc := audioStampRe.FindStringIndex(base); loc != nil {
		base = base[loc[1]:]
	}
	if id, ok := strings.CutSuffix(base, webMark); ok {
		return id, true
	}
	return base, false
}

// audioSub: Unterordner einer Aufnahme je Art – Planungsrunden getrennt von Notizen, damit sich eine Datei
// ohne Eintrag später wieder richtig zuordnen lässt.
func audioSub(mode string) string {
	if mode == "planung" {
		return "planung"
	}
	return "diktat"
}

// audioSource: oberster Ordner je Quelle – Pebble-Ring (pebble) getrennt von der Web-App (app). Zusätzlich trägt der
// Dateiname der Web-App-Aufnahmen „-web“, damit der Reimport sie auch ohne Ordner erkennt.
func audioSource(web bool) string {
	if web {
		return "app"
	}
	return "pebble"
}

// audioDir: Ordner einer Aufnahme – audio/<pebble|app>/<diktat|planung>/JJJJ/MM.
func (a *App) audioDir(web bool, mode string, at time.Time) string {
	return filepath.Join(a.audioRoot(), audioSource(web), audioSub(mode), at.Format("2006/01"))
}

// modeOfPath: Art aus dem Unterordner (relativer Pfad, auch unter pebble/ bzw. app/); ohne Unterordner (vor 1.31) diktat.
func modeOfPath(rel string) string {
	rel = filepath.ToSlash(rel)
	for _, src := range []string{"pebble/", "app/"} {
		rel = strings.TrimPrefix(rel, src)
	}
	if strings.HasPrefix(rel, "planung/") {
		return "planung"
	}
	return "diktat"
}

// sortAudio legt jede bekannte Aufnahme in den Unterordner ihrer Art (MEDIA_DIR/<nutzer>/audio/<diktat|planung>/JJJJ/MM) und
// richtet den Pfad in der Datenbank nach dem Ort der Datei: verschiebt Aufnahmen aus der Zeit vor den
// Unterordnern, folgt einem geänderten Modus und repariert Pfade einer wiederhergestellten älteren Datenbank.
// Gefunden wird eine Datei über ihre Id im Dateinamen. Läuft beim Start.
func (a *App) sortAudio() {
	root := a.audioRoot()
	byID := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && audioMimeOf(p) != "" {
			id, _ := audioIDOf(d.Name())
			byID[id] = p
		}
		return nil
	})
	jobs, err := a.DB.AudioJobs()
	if err != nil {
		logf("Audio einsortieren: %v", err)
		return
	}
	moved, fixed := 0, 0
	for _, j := range jobs {
		cur, ok := byID[j.ID]
		if !ok {
			continue // Datei fehlt: bleibt erkennbar (Abspielen meldet es)
		}
		_, web := audioIDOf(cur)
		web = web || j.Source == "web"
		want := filepath.Join(a.audioDir(web, j.Mode, audioTime(j)), audioFileName(j, cur, web))
		if cur != want {
			if err := a.moveAudio(cur, want); err != nil {
				logf("Audio einsortieren: %s: %v", filepath.Base(cur), err)
				continue
			}
			if err := a.DB.SetAudioPath(j.ID, want); err != nil {
				logf("Audio einsortieren: %v", err)
				os.Remove(want)
				continue
			}
			os.Remove(cur)
			cur = want
			moved++
			continue
		}
		if j.AudioPath != cur {
			if err := a.DB.SetAudioPath(j.ID, cur); err != nil {
				logf("Audio einsortieren: %v", err)
				continue
			}
			fixed++
		}
	}
	if moved > 0 {
		a.removeEmptyDirs(root)
	}
	if moved > 0 || fixed > 0 {
		logf("Audio einsortieren: %d verschoben, %d Pfade angepasst", moved, fixed)
	}
}

// moveAudio legt eine Aufnahme unter neuem Namen ab (das Original löscht der Aufrufer, sobald der Pfad gilt).
// Verschlüsselte Dateien werden neu versiegelt, weil der Dateiname Teil der Verschlüsselung ist.
func (a *App) moveAudio(cur, want string) error {
	if err := os.MkdirAll(filepath.Dir(want), 0o750); err != nil {
		return err
	}
	if _, err := os.Stat(want); err == nil {
		return nil // liegt schon (abgebrochener früherer Lauf: Link bzw. fertig versiegelt)
	}
	if !strings.HasSuffix(cur, schluessel.AudioExt) || plainName(cur) == plainName(want) {
		// unverschlüsselt oder nur ein anderer Ordner: ein Link hält das Original, bis der Pfad gilt
		return os.Link(cur, want)
	}
	data, err := a.readAudio(cur)
	if err != nil {
		return err
	}
	sealed, err := schluessel.SealAudio(a.audioKey, plainName(want), data)
	if err != nil {
		return err
	}
	tmp := want + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(sealed)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, want)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// removeEmptyDirs löscht leere Unterordner (z. B. Monate, deren Aufnahmen nach der Frist gelöscht oder in
// die Unterordner verschoben wurden); root selbst und die Ordner diktat/planung bleiben.
func (a *App) removeEmptyDirs(root string) {
	var dirs []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != root {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- { // tiefste zuerst
		if rel, _ := filepath.Rel(root, dirs[i]); keptAudioDir(filepath.ToSlash(rel)) {
			continue
		}
		if entries, err := os.ReadDir(dirs[i]); err == nil && len(entries) == 0 {
			os.Remove(dirs[i])
		}
	}
}

// audioMimeOf: MIME-Typ zur Dateiendung (Gegenstück zu audioExt).
func audioMimeOf(name string) string {
	switch strings.ToLower(filepath.Ext(plainName(name))) {
	case ".webm":
		return "audio/webm"
	case ".ogg":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	}
	return ""
}

// scanAudio sucht Aufnahmen ohne Eintrag und merkt sich das Ergebnis (orphans liest es).
func (a *App) scanAudio() []orphanAudio {
	paths, ids, err := a.DB.AudioRefs()
	if err != nil {
		logf("Audio-Prüfung: %v", err)
		return a.orphans()
	}
	found := []orphanAudio{}
	recent := time.Now().Add(-time.Minute) // gerade gespeichert, Eintrag folgt gleich
	root := a.audioRoot()
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || audioMimeOf(p) == "" {
			return nil
		}
		base, web := audioIDOf(d.Name())
		if paths[p] || ids[base] {
			return nil
		}
		fi, err := d.Info()
		if err != nil || fi.ModTime().After(recent) {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		found = append(found, orphanAudio{Path: filepath.ToSlash(rel), Mode: modeOfPath(rel), Web: web, Size: fi.Size(), MTime: fi.ModTime().UnixMilli()})
		return nil
	})
	sort.Slice(found, func(i, k int) bool { return found[i].MTime < found[k].MTime })
	orphanMu.Lock()
	changed := len(found) != len(orphanList[a.UserID])
	orphanList[a.UserID] = found
	orphanMu.Unlock()
	if changed && len(found) > 0 {
		logf("Audio-Prüfung: %d Aufnahme(n) ohne Eintrag", len(found))
	}
	return found
}

func (a *App) orphans() []orphanAudio {
	orphanMu.Lock()
	defer orphanMu.Unlock()
	return append([]orphanAudio(nil), orphanList[a.UserID]...)
}

// importAudio legt für eine Aufnahme ohne Eintrag einen neuen Eintrag an; die Datei bleibt, wo sie ist.
func (a *App) importAudio(o orphanAudio) error {
	path := filepath.Join(a.audioRoot(), filepath.FromSlash(o.Path))
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	base, web := audioIDOf(path)
	_, ids, err := a.DB.AudioRefs()
	if err != nil {
		return err
	}
	id := store.NewID()
	if jobIDRe.MatchString(base) && !ids[base] {
		id = base // ursprüngliche Id aus dem Dateinamen
	}
	at := fi.ModTime().UnixMilli()
	source := "import" // vom Ring
	if web {
		source = "web"
	}
	j := &store.Job{ID: id, DeliveryID: "import-" + id, Source: source, Trigger: "import", Mode: modeOfPath(o.Path),
		ReceivedAt: at, RecordedAt: at, AudioPath: path, AudioMime: audioMimeOf(path), State: store.StateNew}
	if _, err := a.DB.InsertJob(j); err != nil {
		return err
	}
	logf("Audio-Import: %s → Eintrag %s", o.Path, id)
	a.changed(j.ID)
	return nil
}

// handleAudioOrphans: Aufnahmen ohne Eintrag (prüft neu).
func (a *App) handleAudioOrphans(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"dateien": a.scanAudio()})
}

// handleAudioImport importiert eine Datei ({datei}) oder alle ({alle: true}).
func (a *App) handleAudioImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Datei string `json:"datei"`
		Alle  bool   `json:"alle"`
	}
	if readJSON(r, &in) != nil || (in.Datei == "" && !in.Alle) {
		writeErr(w, 400, "ungueltig", "Datei fehlt")
		return
	}
	n := 0
	for _, o := range a.scanAudio() {
		if !in.Alle && o.Path != in.Datei {
			continue
		}
		if err := a.importAudio(o); err != nil {
			logf("Audio-Import: %s: %v", o.Path, err)
			writeErr(w, 500, "speicher", "Import fehlgeschlagen")
			return
		}
		n++
	}
	if n == 0 {
		writeErr(w, 404, "fehlt", "Datei nicht gefunden")
		return
	}
	a.Wake()
	writeJSON(w, 200, map[string]any{"importiert": n, "dateien": a.scanAudio()})
}

// mp4Seconds liest die Länge einer m4a/mp4-Aufnahme aus dem mvhd-Kasten (-1 = unbekannt).
func mp4Seconds(b []byte) float64 {
	var walk func(b []byte) float64
	walk = func(b []byte) float64 {
		for len(b) >= 8 {
			size := int(uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]))
			typ := string(b[4:8])
			hdr := 8
			if size == 1 && len(b) >= 16 {
				size, hdr = int(be64(b[8:16])), 16
			} else if size == 0 {
				size = len(b)
			}
			if size < hdr || size > len(b) {
				return -1
			}
			body := b[hdr:size]
			switch typ {
			case "moov":
				return walk(body)
			case "mvhd":
				if len(body) >= 32 && body[0] == 1 {
					return float64(be64(body[24:32])) / float64(be32(body[20:24]))
				}
				if len(body) >= 20 {
					if ts := be32(body[12:16]); ts > 0 {
						return float64(be32(body[16:20])) / float64(ts)
					}
				}
				return -1
			}
			b = b[size:]
		}
		return -1
	}
	return walk(b)
}

func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}
func be64(b []byte) uint64 { return uint64(be32(b[:4]))<<32 | uint64(be32(b[4:8])) }

var (
	secondsMu    sync.Mutex
	secondsCache = map[string]float64{} // Pfad+Größe → Länge; einmal gelesen, im Speicher gehalten
)

// audioStats: Zahl, Durchschnittsgröße und -länge der genannten Aufnahmen (Länge nur m4a/mp4; fehlende Dateien zählen nicht).
func (a *App) audioStats(paths []string) map[string]any {
	var n, withLen int
	var bytes int64
	var secs float64
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() || audioMimeOf(p) == "" {
			continue
		}
		n++
		bytes += fi.Size()
		ext := strings.ToLower(filepath.Ext(plainName(p)))
		if ext != ".m4a" && ext != ".mp4" {
			continue
		}
		key := p + "|" + strconv.FormatInt(fi.Size(), 10)
		secondsMu.Lock()
		s, ok := secondsCache[key]
		secondsMu.Unlock()
		if !ok {
			s = a.audioSeconds(p)
			secondsMu.Lock()
			secondsCache[key] = s
			secondsMu.Unlock()
		}
		if s >= 0 {
			withLen++
			secs += s
		}
	}
	out := map[string]any{"anzahl": n}
	if n > 0 {
		out["schnitt_groesse"] = bytes / int64(n)
	}
	if withLen > 0 {
		out["schnitt_sekunden"] = secs / float64(withLen)
		out["gesamt_sekunden"] = secs
	}
	return out
}

// keptAudioDir: Grundordner, die auch leer bleiben (pebble/ und app/ je mit diktat/ und planung/).
func keptAudioDir(rel string) bool {
	switch rel {
	case "pebble", "app", "pebble/diktat", "pebble/planung", "app/diktat", "app/planung":
		return true
	}
	return false
}
