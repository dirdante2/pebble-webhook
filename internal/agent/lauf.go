package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// systemPrompt: Zusatz zur Anweisung von Claude Code für jeden Auftrag.
const systemPrompt = `Du bist der Server-Agent des Nutzers. Aufträge kommen aus der Pebble-Web-App (Text oder Diktat), der Nutzer ist nicht live dabei und kann keine Rückfragen beantworten.
- Führe den Auftrag selbstständig aus. Ist er unklar oder zu gefährlich, tu nichts Wirksames und sag knapp, was fehlt.
- Werkzeuge mit Wirkung (Neustarts, Updates, Schreiben, Löschen) gibt der Nutzer vor der Ausführung einzeln frei. Lehnt er ab, versuch es nicht auf anderem Weg, sondern melde es.
- Fasse wirksame Schritte zu wenigen Befehlen zusammen, damit der Nutzer nicht viele Freigaben braucht.
- Nenne Ziele in wirksamen Werkzeugaufrufen so, wie der Nutzer sie nennt (Name statt nur ID, wenn das Werkzeug Namen annimmt): Schritte, die erkennbar genau dem Auftrag entsprechen, laufen ohne Freigabe.
- Beschreibe jeden Bash-Befehl im Feld description mit einem kurzen deutschen Satz, den auch ein Laie versteht (was und wo, ohne Befehlssyntax).
- Am Ende: extrem knappe Zusammenfassung auf Deutsch (was getan, Ergebnis, offene Punkte), Grammatik zugunsten der Kürze.`

const (
	maxToolText   = 400
	maxOutputText = 1500
)

// limits: Zeitlimit, Wartezeit auf Freigaben und Kostenlimit – aus der Web-App, sonst aus der Umgebung.
func (a *Agent) limits(t task) (run, approve time.Duration, budget string) {
	run, approve, budget = a.cfg.MaxRun, a.cfg.ApproveFor, a.cfg.MaxBudget
	if st := t.Settings; st != nil {
		if st.MaxMinutes > 0 {
			run = time.Duration(st.MaxMinutes) * time.Minute
		}
		if st.ApproveMins > 0 {
			approve = time.Duration(st.ApproveMins) * time.Minute
		}
		if st.MaxUSD > 0 {
			budget = strconv.FormatFloat(st.MaxUSD, 'f', 2, 64)
		}
	}
	return
}

func (a *Agent) runTask(parent context.Context, t task) {
	maxRun, _, _ := a.limits(t)
	ctx, cancel := context.WithTimeout(parent, maxRun)
	defer cancel()
	a.mu.Lock()
	a.running, a.current, a.cancel, a.canceled = t.ID, t, cancel, false
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.running, a.cancel = "", nil
		a.mu.Unlock()
	}()
	log.Printf("Auftrag %s: Start", t.ID)
	if a.post(t.ID, "start", "", 0, "") {
		a.post(t.ID, "abgebrochen", "Vor dem Start abgebrochen", 0, "")
		return
	}
	res, err := a.claude(ctx, t)
	a.mu.Lock()
	canceled := a.canceled
	a.mu.Unlock()
	switch {
	case canceled:
		a.post(t.ID, "abgebrochen", "Vom Nutzer abgebrochen", res.cost, "")
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		a.post(t.ID, "fehler", fmt.Sprintf("Zeitlimit (%s) überschritten", maxRun), res.cost, "")
	case err != nil:
		a.post(t.ID, "fehler", err.Error(), res.cost, "")
	default:
		a.post(t.ID, "ende", res.text, res.cost, "")
	}
	log.Printf("Auftrag %s: Ende (%v)", t.ID, err)
}

type result struct {
	text string
	cost float64
}

// claude startet `claude -p` im Arbeitsordner, reicht den Auftrag über stdin und meldet den Verlauf.
func (a *Agent) claude(ctx context.Context, t task) (result, error) {
	exe, err := os.Executable()
	if err != nil {
		return result{}, err
	}
	_, approve, budget := a.limits(t)
	hookTimeout := int((approve + time.Minute).Seconds())
	settings, _ := json.Marshal(map[string]any{"hooks": map[string]any{"PreToolUse": []any{map[string]any{
		"matcher": "*", "hooks": []any{map[string]any{"type": "command", "command": shellQuote(exe) + " agent-hook", "timeout": hookTimeout}}}}}})
	// Nur eigene Einstellungen: Hooks und Rechte der normalen Claude-Sitzungen gelten hier nicht.
	prompt := systemPrompt
	if t.Lang == "en" {
		prompt += "\n- Sprache: Der Nutzer liest Englisch. Bash-description und Zusammenfassung auf Englisch statt Deutsch."
	}
	env := strings.TrimSpace(a.cfg.Context)
	if t.Settings != nil && strings.TrimSpace(t.Settings.Context) != "" {
		env = strings.TrimSpace(env + "\n" + t.Settings.Context)
	}
	if env != "" {
		prompt += "\n\nUmgebung:\n" + env
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose",
		"--settings", string(settings), "--append-system-prompt", prompt}
	if !a.cfg.FullSession {
		// eigen: nur eigene Einstellungen und MCP-Datei; volle Sitzung: wie `claude` des Kontos (MCP, CLAUDE.md, Hooks)
		args = append(args, "--setting-sources", "local", "--strict-mcp-config")
	}
	if a.cfg.MCP != "" {
		args = append(args, "--mcp-config", a.cfg.MCP)
	}
	if a.cfg.Model != "" {
		args = append(args, "--model", a.cfg.Model)
	}
	if budget != "" {
		args = append(args, "--max-budget-usd", budget)
	}
	cmd := exec.Command(a.cfg.Claude, args...)
	cmd.Dir = a.cfg.Dir
	cmd.Stdin = strings.NewReader(t.Text)
	cmd.Env = append(os.Environ(), fmt.Sprintf("PEBBLE_AGENT_HOOK=http://127.0.0.1:%d/hook", a.cfg.HookPort),
		"PEBBLE_AGENT_HOOK_KEY="+a.hookKey, "PEBBLE_AGENT_TASK="+t.ID)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stderr tail
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return result{}, err
	}
	if err := cmd.Start(); err != nil {
		return result{}, fmt.Errorf("claude startet nicht: %w", err)
	}
	stopped := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-stopped:
			case <-time.After(5 * time.Second):
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		case <-stopped:
		}
	}()
	var res result
	var final *streamResult
	tools := map[string]string{} // tool_use_id → Name
	sessionPosted := false
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 256*1024), 16<<20)
	for sc.Scan() {
		var m streamMsg
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch m.Type {
		case "system":
			if m.Subtype == "init" && m.SessionID != "" && !sessionPosted {
				sessionPosted = true
				a.post(t.ID, "text", fmt.Sprintf("Sitzung %s – weiterführen: cd %s && claude --resume %s", m.SessionID, shellQuote(a.cfg.Dir), m.SessionID), 0, "")
			}
		case "assistant":
			for _, c := range m.Message.Content {
				switch c.Type {
				case "text":
					if s := strings.TrimSpace(c.Text); s != "" {
						a.post(t.ID, "text", s, 0, "")
					}
				case "tool_use":
					tools[c.ID] = c.Name
					a.post(t.ID, "werkzeug", toolSummary(c.Name, c.Input), 0, "")
				}
			}
		case "user":
			for _, c := range m.Message.Content {
				if c.Type != "tool_result" {
					continue
				}
				if s := clip(strings.TrimSpace(c.resultText()), maxOutputText); s != "" && tools[c.ToolUseID] != "Read" {
					if c.IsError {
						s = "⚠ " + s
					}
					a.post(t.ID, "ausgabe", s, 0, "")
				}
			}
		case "result":
			final = &streamResult{IsError: m.IsError, Result: m.Result, Cost: m.Cost, Subtype: m.Subtype}
			res = result{text: m.Result, cost: m.Cost}
		}
	}
	close(stopped)
	werr := cmd.Wait()
	switch {
	case final != nil && !final.IsError:
		if strings.TrimSpace(res.text) == "" {
			res.text = "Fertig (ohne Zusammenfassung)"
		}
		return res, nil
	case final != nil:
		msg := strings.TrimSpace(final.Result)
		if msg == "" {
			msg = final.Subtype
		}
		return res, fmt.Errorf("claude: %s", msg)
	case werr != nil:
		return res, fmt.Errorf("claude beendet: %v %s", werr, strings.TrimSpace(stderr.String()))
	default:
		return res, errors.New("claude lieferte kein Ergebnis")
	}
}

type streamMsg struct {
	Type      string  `json:"type"`
	Subtype   string  `json:"subtype"`
	IsError   bool    `json:"is_error"`
	Result    string  `json:"result"`
	Cost      float64 `json:"total_cost_usd"`
	SessionID string  `json:"session_id"`
	Message   struct {
		Content []streamContent `json:"content"`
	} `json:"message"`
}

type streamContent struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type streamResult struct {
	IsError bool
	Result  string
	Cost    float64
	Subtype string
}

// resultText: Inhalt eines tool_result – Text oder Liste von Textteilen.
func (c streamContent) resultText() string {
	var s string
	if json.Unmarshal(c.Content, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	json.Unmarshal(c.Content, &parts)
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			b.WriteString(p.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func toolSummary(name string, input json.RawMessage) string {
	if name == "Bash" {
		var in struct {
			Command string `json:"command"`
		}
		json.Unmarshal(input, &in)
		return "Bash: " + clip(in.Command, maxToolText)
	}
	return strings.TrimPrefix(name, "mcp__") + " " + clip(compact(input), maxToolText)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " …"
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// tail behält die letzten 4 KB (Fehlerausgabe von claude).
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
