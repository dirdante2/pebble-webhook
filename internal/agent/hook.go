package agent

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"pebble-webhook/internal/geheim"
	"time"
)

// Freigabe-Hook: claude ruft vor jedem Werkzeug `pebble-webhook agent-hook` auf (PreToolUse). Der Hook reicht den
// Aufruf an den Daemon (127.0.0.1, Schlüssel je Daemon-Start) weiter; der prüft ihn (regeln.go) und wartet bei
// kritischen Aufrufen auf die Entscheidung aus der Web-App.

type hookRequest struct {
	Task  string          `json:"task"`
	Tool  string          `json:"tool_name"`
	Input json.RawMessage `json:"tool_input"`
}

type hookAnswer struct {
	Allow  bool   `json:"erlaubt"`
	Reason string `json:"grund"`
}

func (a *Agent) handleHook(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Agent-Key")), []byte(a.hookKey)) != 1 {
		http.Error(w, "verboten", http.StatusForbidden)
		return
	}
	var in hookRequest
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
		http.Error(w, "ungültig", http.StatusBadRequest)
		return
	}
	ans := a.decide(r, in)
	json.NewEncoder(w).Encode(ans)
}

func (a *Agent) decide(r *http.Request, in hookRequest) hookAnswer {
	a.mu.Lock()
	running, cur := a.running, a.current
	a.mu.Unlock()
	if in.Task == "" || in.Task != running {
		return hookAnswer{Reason: "Kein laufender Auftrag"}
	}
	var allowed []string
	if cur.Settings != nil {
		allowed = cur.Settings.Allowed
	}
	_, approveFor, _ := a.limits(cur)
	d := Classify(in.Tool, in.Input, allowed...)
	if d.Safe {
		return hookAnswer{Allow: true, Reason: "lesend"}
	}
	// Unbekannt für die festen Regeln: der Server fragt das Entscheidungsmodell, ob es nur liest.
	if a.readOnly(in.Tool, in.Input) {
		return hookAnswer{Allow: true, Reason: "lesend (Entscheidungsmodell)"}
	}
	// Ändernd, aber genau vom Nutzer verlangt und ohne hohes Risiko (kein Löschen, kein Sammelbefehl mit Wirkung).
	if a.matchesTask(in.Task, in.Tool, in.Input) {
		return hookAnswer{Allow: true, Reason: "vom Auftrag gedeckt (Entscheidungsmodell)"}
	}
	b := make([]byte, 12)
	rand.Read(b)
	id := hex.EncodeToString(b)
	ch := make(chan string, 1)
	a.mu.Lock()
	a.waiters[id] = ch
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.waiters, id)
		a.mu.Unlock()
	}()
	log.Printf("Auftrag %s: Freigabe %s angefragt", in.Task, id)
	if a.post(in.Task, "freigabe", d.Reason, 0, id) {
		return hookAnswer{Reason: "Auftrag abgebrochen"}
	}
	timeout := time.NewTimer(approveFor)
	defer timeout.Stop()
	poll := time.NewTicker(10 * time.Second)
	defer poll.Stop()
	for {
		select {
		case dec := <-ch:
			return answerFor(dec)
		case <-poll.C:
			if dec, cancel := a.approvalState(id); dec != "" {
				return answerFor(dec)
			} else if cancel {
				return hookAnswer{Reason: "Auftrag abgebrochen"}
			}
		case <-timeout.C:
			a.post(in.Task, "weiter", fmt.Sprintf("Keine Freigabe innerhalb von %s – abgelehnt", approveFor), 0, "")
			return hookAnswer{Reason: "Keine Freigabe erhalten – Schritt nicht ausgeführt"}
		case <-r.Context().Done():
			return hookAnswer{Reason: "Hook beendet"}
		}
	}
}

// readOnly fragt den Server (Entscheidungsmodell), ob ein Aufruf nur liest; gemerkt je Aufruf für diese Laufzeit.
// Nie bei Werkzeugen, die immer schreiben (Dateien ändern).
func (a *Agent) readOnly(tool string, input json.RawMessage) bool {
	switch tool {
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return false
	}
	key := tool + "\x00" + string(input)
	a.mu.Lock()
	v, ok := a.readCache[key]
	a.mu.Unlock()
	if ok {
		return v
	}
	body, _ := json.Marshal(map[string]string{"werkzeug": tool, "eingabe": geheim.Mask(string(input))})
	req, _ := http.NewRequest("POST", a.cfg.URL+"/api/agent/geraet/pruefen", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var out struct {
		ReadOnly bool `json:"lesend"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out) != nil {
		return false
	}
	a.mu.Lock()
	if len(a.readCache) > 500 {
		a.readCache = map[string]bool{}
	}
	a.readCache[key] = out.ReadOnly
	a.mu.Unlock()
	if out.ReadOnly {
		log.Printf("Lesend laut Entscheidungsmodell: %s %s", tool, clip(string(input), 200))
	}
	return out.ReadOnly
}

func answerFor(dec string) hookAnswer {
	if dec == "erlaubt" {
		return hookAnswer{Allow: true, Reason: "Vom Nutzer freigegeben"}
	}
	return hookAnswer{Reason: "Vom Nutzer abgelehnt – nicht auf anderem Weg versuchen"}
}

// RunHook: Unterbefehl `agent-hook` – liest die Hook-Eingabe von claude (stdin) und schreibt die Entscheidung.
// Ohne erreichbaren Daemon wird abgelehnt.
func RunHook(stdin io.Reader, stdout io.Writer) {
	ans := hookAnswer{Reason: "Agent nicht erreichbar"}
	defer func() {
		decision := "deny"
		if ans.Allow {
			decision = "allow"
		}
		json.NewEncoder(stdout).Encode(map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName": "PreToolUse", "permissionDecision": decision, "permissionDecisionReason": ans.Reason}})
	}()
	raw, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
	if err != nil {
		return
	}
	var in hookRequest
	if json.Unmarshal(raw, &in) != nil {
		ans.Reason = "Hook-Eingabe nicht lesbar"
		return
	}
	in.Task = os.Getenv("PEBBLE_AGENT_TASK")
	body, _ := json.Marshal(in)
	req, err := http.NewRequest("POST", os.Getenv("PEBBLE_AGENT_HOOK"), bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("X-Agent-Key", os.Getenv("PEBBLE_AGENT_HOOK_KEY"))
	resp, err := (&http.Client{Timeout: 2 * time.Hour}).Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&ans) != nil {
		ans = hookAnswer{Reason: "Agent antwortet nicht"}
	}
}
