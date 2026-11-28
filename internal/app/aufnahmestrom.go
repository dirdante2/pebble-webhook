package app

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Aufnahme-Strom: die Web-App schickt eine laufende Aufnahme in Teilen (je etwa 1 s) vorab, beim Stopp kommt nur noch
// der Auftrag mit strom=<Zahl der Teile>. Die Teile liegen nur im Speicher (keine unverschlüsselten Dateien);
// fehlt etwas (Netz weg, Neustart), antwortet der Server 409 strom_unvollstaendig und die App schickt die ganze Datei.

const (
	streamPartMax  = 1 << 20          // höchstens 1 MB je Teil
	streamMaxParts = 600              // höchstens 600 Teile je Aufnahme
	streamMaxOpen  = 5                // gleichzeitig offene Aufnahmen je Nutzer
	streamTTL      = 15 * time.Minute // unvollendete Aufnahmen verfallen danach
)

type audioStream struct {
	mime  string
	parts map[int][]byte
	size  int
	seen  time.Time
}

type audioStreams struct {
	mu sync.Mutex
	m  map[string]*audioStream
}

// purge entfernt verfallene Aufnahmen; mu muss gehalten sein.
func (s *audioStreams) purge(now time.Time) {
	for id, st := range s.m {
		if now.Sub(st.seen) > streamTTL {
			delete(s.m, id)
		}
	}
}

// handleStreamPart: POST /api/aufnahmen/{id}/teil?n=<k> – Rohkörper = Teil k der Aufnahme id.
func (a *App) handleStreamPart(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	n, err := strconv.Atoi(r.URL.Query().Get("n"))
	if id == "" || len(id) > 100 || err != nil || n < 0 || n >= streamMaxParts {
		writeErr(w, 400, "ungueltig", "Teil nicht lesbar")
		return
	}
	mimeType := r.Header.Get("Content-Type")
	if !strings.HasPrefix(mimeType, "audio/") && !strings.HasPrefix(mimeType, "video/") {
		writeErr(w, 400, "ungueltig", "Die Datei ist keine Aufnahme")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, streamPartMax))
	if err != nil || len(data) == 0 {
		writeErr(w, http.StatusRequestEntityTooLarge, "gross", "Teil zu groß oder nicht lesbar")
		return
	}
	s := &a.streams
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.purge(now)
	if s.m == nil {
		s.m = map[string]*audioStream{}
	}
	st := s.m[id]
	if st == nil {
		if len(s.m) >= streamMaxOpen {
			writeErr(w, http.StatusTooManyRequests, "zu_viele", "Zu viele laufende Aufnahmen")
			return
		}
		st = &audioStream{mime: mimeType, parts: map[int][]byte{}}
		s.m[id] = st
	}
	if old, ok := st.parts[n]; ok {
		st.size -= len(old)
	}
	if st.size+len(data) > webNoteMaxBytes {
		delete(s.m, id)
		writeErr(w, http.StatusRequestEntityTooLarge, "gross", "Aufnahme zu groß oder nicht lesbar")
		return
	}
	st.parts[n], st.size, st.seen = data, st.size+len(data), now
	w.WriteHeader(http.StatusNoContent)
}

// takeStream setzt die Teile 0..n-1 der Aufnahme id zusammen und gibt sie frei; ok=false, wenn etwas fehlt
// (dann bleiben die Teile liegen, die App schickt die ganze Datei).
func (a *App) takeStream(id string, n int) (data []byte, mimeType string, ok bool) {
	s := &a.streams
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.m[id]
	if st == nil || n <= 0 || len(st.parts) != n {
		return nil, "", false
	}
	var buf bytes.Buffer
	buf.Grow(st.size)
	for i := 0; i < n; i++ {
		p, ok := st.parts[i]
		if !ok {
			return nil, "", false
		}
		buf.Write(p)
	}
	delete(s.m, id)
	return buf.Bytes(), st.mime, true
}

// webAudio liest die Aufnahme einer Web-Eingabe: Feld audio oder, mit strom=<n>, die vorab geschickten Teile
// zu client_id. data=nil ohne Aufnahme; ok=false: Fehler, Antwort ist schon geschrieben.
func (a *App) webAudio(w http.ResponseWriter, r *http.Request) (data []byte, mimeType string, ok bool) {
	if f, hdr, err := r.FormFile("audio"); err == nil {
		data, err = io.ReadAll(f)
		f.Close()
		if err != nil || len(data) == 0 {
			writeErr(w, 400, "ungueltig", "Aufnahme nicht lesbar")
			return nil, "", false
		}
		mimeType = hdr.Header.Get("Content-Type")
	} else if v := r.FormValue("strom"); v != "" {
		n, _ := strconv.Atoi(v)
		data, mimeType, ok = a.takeStream(strings.TrimSpace(r.FormValue("client_id")), n)
		if !ok {
			writeErr(w, http.StatusConflict, "strom_unvollstaendig", "Aufnahme unvollständig angekommen")
			return nil, "", false
		}
	} else {
		return nil, "", true
	}
	if !strings.HasPrefix(mimeType, "audio/") && !strings.HasPrefix(mimeType, "video/") {
		writeErr(w, 400, "ungueltig", "Die Datei ist keine Aufnahme")
		return nil, "", false
	}
	return data, mimeType, true
}
