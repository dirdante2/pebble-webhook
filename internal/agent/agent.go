// Package agent: der Agent auf einem Server des Nutzers (`pebble-webhook agent`). Er hält ausgehend einen Strom
// (SSE) zum Pebble-Webhook offen, nimmt Aufträge an, arbeitet sie nacheinander mit Claude Code (`claude -p`) ab und
// meldet jeden Schritt zurück. Kritische Werkzeugaufrufe hält ein PreToolUse-Hook an, bis der Nutzer sie in der
// Web-App freigibt (hook.go, regeln.go).
package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"pebble-webhook/internal/geheim"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config: Einstellungen aus der Umgebung (systemd EnvironmentFile).
type Config struct {
	URL         string        // PEBBLE_AGENT_URL: Adresse des Pebble-Webhooks (https://…)
	Token       string        // PEBBLE_AGENT_TOKEN: Agent-Token aus der Web-App (Agent → Zugang)
	Dir         string        // PEBBLE_AGENT_DIR: Arbeitsordner für claude
	Claude      string        // PEBBLE_AGENT_CLAUDE: Pfad zu claude (Vorgabe: claude)
	MCP         string        // PEBBLE_AGENT_MCP: MCP-Konfiguration (JSON-Datei); leer = keine MCP-Server
	Model       string        // PEBBLE_AGENT_MODELL: Modell für claude (leer = Vorgabe)
	Context     string        // PEBBLE_AGENT_KONTEXT: Hinweise zur Umgebung für jeden Auftrag (wo der Agent läuft, Ziele …)
	MaxBudget   string        // PEBBLE_AGENT_MAX_USD: Kostenlimit je Auftrag (leer = keins)
	MaxRun      time.Duration // PEBBLE_AGENT_MAX_MINUTEN: Zeitlimit je Auftrag (Vorgabe 30)
	HookPort    int           // PEBBLE_AGENT_HOOK_PORT: lokaler Port für den Freigabe-Hook (Vorgabe 8791)
	ApproveFor  time.Duration // PEBBLE_AGENT_FREIGABE_MINUTEN: Wartezeit auf eine Freigabe (Vorgabe 10)
	FullSession bool          // PEBBLE_AGENT_SITZUNG=voll: normale Claude-Einstellungen (MCP-Server, CLAUDE.md, Hooks, Skills) wie eine eigene Sitzung
}

func ConfigFromEnv() (Config, error) {
	c := Config{URL: strings.TrimRight(os.Getenv("PEBBLE_AGENT_URL"), "/"), Token: os.Getenv("PEBBLE_AGENT_TOKEN"),
		Dir: os.Getenv("PEBBLE_AGENT_DIR"), Claude: os.Getenv("PEBBLE_AGENT_CLAUDE"), MCP: os.Getenv("PEBBLE_AGENT_MCP"),
		Model: os.Getenv("PEBBLE_AGENT_MODELL"), Context: os.Getenv("PEBBLE_AGENT_KONTEXT"), MaxBudget: os.Getenv("PEBBLE_AGENT_MAX_USD")}
	if c.URL == "" || c.Token == "" {
		return c, errors.New("PEBBLE_AGENT_URL und PEBBLE_AGENT_TOKEN fehlen")
	}
	if !strings.HasPrefix(c.URL, "https://") && !strings.HasPrefix(c.URL, "http://") {
		return c, errors.New("PEBBLE_AGENT_URL muss mit https:// beginnen")
	}
	if c.Dir == "" {
		return c, errors.New("PEBBLE_AGENT_DIR fehlt")
	}
	switch s := strings.TrimSpace(os.Getenv("PEBBLE_AGENT_SITZUNG")); s {
	case "", "eigen":
	case "voll":
		c.FullSession = true
	default:
		return c, fmt.Errorf("PEBBLE_AGENT_SITZUNG: %q unbekannt (eigen oder voll)", s)
	}
	if c.Claude == "" {
		c.Claude = "claude"
	}
	num := func(key string, def int) (int, error) {
		v := os.Getenv(key)
		if v == "" {
			return def, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%s: keine positive Zahl", key)
		}
		return n, nil
	}
	m, err := num("PEBBLE_AGENT_MAX_MINUTEN", 30)
	if err != nil {
		return c, err
	}
	c.MaxRun = time.Duration(m) * time.Minute
	if c.HookPort, err = num("PEBBLE_AGENT_HOOK_PORT", 8791); err != nil {
		return c, err
	}
	f, err := num("PEBBLE_AGENT_FREIGABE_MINUTEN", 10)
	if err != nil {
		return c, err
	}
	c.ApproveFor = time.Duration(f) * time.Minute
	return c, nil
}

// Agent: Zustand des laufenden Daemons.
type Agent struct {
	cfg     Config
	http    *http.Client
	hookKey string

	mu         sync.Mutex
	queue      []task
	known      map[string]bool        // in dieser Laufzeit angenommene Aufträge
	running    string                 // Id des laufenden Auftrags
	current    task                   // laufender Auftrag (Einstellungen für den Hook)
	cancel     context.CancelFunc     // bricht den laufenden Auftrag ab
	canceled   bool                   // Abbruch durch den Nutzer (nicht Zeitlimit)
	waiters    map[string]chan string // Freigabe-Id → Entscheidung
	readCache  map[string]bool        // Prüfung „nur lesend“ je Aufruf
	matchCache map[string]bool        // Prüfung „passt zum Auftrag“ je Auftrag und Aufruf
	wake       chan struct{}
}

type task struct {
	ID       string        `json:"id"`
	Text     string        `json:"text"`
	State    string        `json:"stand"`
	Settings *taskSettings `json:"einstellungen"`
	Lang     string        `json:"sprache"` // Sprache des Nutzers (de | en); leer = de
}

// taskSettings: Einstellungen aus der Web-App, mit jedem Auftrag geliefert (überlagern die Umgebung).
type taskSettings struct {
	Context     string   `json:"kontext"`
	MaxMinutes  int      `json:"max_minuten"`
	ApproveMins int      `json:"freigabe_minuten"`
	MaxUSD      float64  `json:"max_usd"`
	Allowed     []string `json:"erlaubt"`
}

func New(cfg Config) *Agent {
	b := make([]byte, 16)
	rand.Read(b)
	return &Agent{cfg: cfg, http: &http.Client{Timeout: 30 * time.Second}, hookKey: hex.EncodeToString(b),
		known: map[string]bool{}, waiters: map[string]chan string{}, readCache: map[string]bool{}, wake: make(chan struct{}, 1)}
}

// Run startet Hook-Server, Arbeiter und Strom; endet erst mit ctx.
func (a *Agent) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", a.cfg.HookPort))
	if err != nil {
		return fmt.Errorf("Hook-Port: %w", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(a.handleHook), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	go a.worker(ctx)
	log.Printf("Agent verbindet sich mit %s", a.cfg.URL)
	wait := 2 * time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := a.stream(ctx)
		if ctx.Err() != nil {
			break
		}
		if time.Since(start) > time.Minute {
			wait = 2 * time.Second
		}
		log.Printf("Strom getrennt (%v), neuer Versuch in %s", err, wait)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		if wait < time.Minute {
			wait *= 2
		}
	}
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.mu.Unlock()
	return nil
}

// stream liest den SSE-Strom, bis er abbricht. Bleibt er 90 s stumm (der Server pingt alle 25 s), gilt er als tot.
func (a *Agent) stream(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", a.cfg.URL+"/api/agent/geraet/strom", nil)
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return fmt.Errorf("HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	log.Printf("Strom verbunden")
	alive := time.AfterFunc(90*time.Second, cancel)
	defer alive.Stop()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	var event, data string
	for sc.Scan() {
		alive.Reset(90 * time.Second)
		line := sc.Text()
		switch {
		case line == "":
			if event != "" {
				a.onEvent(event, data)
			}
			event, data = "", ""
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data += strings.TrimPrefix(line, "data: ")
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return io.EOF
}

func (a *Agent) onEvent(event, data string) {
	switch event {
	case "auftrag":
		var t struct {
			task
			Cancel bool `json:"abbruch"`
		}
		if json.Unmarshal([]byte(data), &t) != nil || t.ID == "" {
			return
		}
		a.mu.Lock()
		known := a.known[t.ID]
		a.mu.Unlock()
		switch {
		case known:
		case t.State == "" || t.State == "wartet":
			if t.Cancel {
				a.post(t.ID, "abgebrochen", "Vor dem Start abgebrochen", 0, "")
				return
			}
			a.mu.Lock()
			a.known[t.ID] = true
			a.queue = append(a.queue, t.task)
			a.mu.Unlock()
			select {
			case a.wake <- struct{}{}:
			default:
			}
		default:
			// Lief schon, aber nicht in diesem Prozess: der Agent wurde neu gestartet.
			a.post(t.ID, "fehler", "Agent wurde neu gestartet – Auftrag unterbrochen", 0, "")
		}
	case "abbruch":
		var in struct {
			ID string `json:"id"`
		}
		json.Unmarshal([]byte(data), &in)
		a.mu.Lock()
		if a.running == in.ID && a.cancel != nil {
			a.canceled = true
			a.cancel()
		}
		for i, t := range a.queue {
			if t.ID == in.ID {
				a.queue = append(a.queue[:i], a.queue[i+1:]...)
				break
			}
		}
		a.mu.Unlock()
	case "entscheid":
		var in struct {
			ID       string `json:"freigabe"`
			Decision string `json:"entscheidung"`
		}
		json.Unmarshal([]byte(data), &in)
		a.mu.Lock()
		ch := a.waiters[in.ID]
		a.mu.Unlock()
		if ch != nil {
			select {
			case ch <- in.Decision:
			default:
			}
		}
	}
}

// worker arbeitet die Warteschlange nacheinander ab.
func (a *Agent) worker(ctx context.Context) {
	for {
		a.mu.Lock()
		var t *task
		if len(a.queue) > 0 {
			t = &a.queue[0]
			a.queue = a.queue[1:]
		}
		a.mu.Unlock()
		if t == nil {
			select {
			case <-ctx.Done():
				return
			case <-a.wake:
			}
			continue
		}
		a.runTask(ctx, *t)
	}
}

// post meldet ein Ereignis an den Server (mit wenigen Wiederholungen bei Netzfehlern).
func (a *Agent) post(id, kind, text string, cost float64, approval string) (cancel bool) {
	// Zugangsdaten verlassen den Server des Agenten nicht (Notiz, Push, Modell).
	body, _ := json.Marshal(map[string]any{"art": kind, "text": geheim.Mask(text), "kosten": cost, "freigabe": approval})
	for try := 0; try < 4; try++ {
		req, _ := http.NewRequest("POST", a.cfg.URL+"/api/agent/geraet/auftraege/"+id, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := a.http.Do(req)
		if err == nil {
			var out struct {
				Cancel bool `json:"abbruch"`
			}
			json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out)
			resp.Body.Close()
			if resp.StatusCode < 500 {
				if resp.StatusCode >= 400 {
					log.Printf("Ereignis %s/%s: HTTP %d", id, kind, resp.StatusCode)
				}
				return out.Cancel
			}
			err = fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		log.Printf("Ereignis %s/%s: %v", id, kind, err)
		time.Sleep(time.Duration(1<<try) * time.Second)
	}
	return false
}

// approvalState fragt die Entscheidung direkt ab (falls der Strom sie verpasst hat).
func (a *Agent) approvalState(id string) (decision string, cancel bool) {
	req, _ := http.NewRequest("GET", a.cfg.URL+"/api/agent/geraet/freigaben/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	resp, err := a.http.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	var out struct {
		Decision string `json:"entscheidung"`
		Cancel   bool   `json:"abbruch"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out)
	return out.Decision, out.Cancel
}
