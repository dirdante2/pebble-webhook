package agent

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"

	"pebble-webhook/internal/geheim"
)

// Ändernde Schritte ohne Freigabe: nur wenn sie kein hohes Risiko haben (fest geprüft) und das Entscheidungsmodell
// bestätigt, dass sie genau dem Auftrag des Nutzers entsprechen (eine Aktion, ein genanntes Ziel).

// riskyWords: Wörter in MCP-Werkzeugnamen, die immer eine Freigabe brauchen (Löschen, Zurücksetzen, Überschreiben).
// Sammelbefehle (steuern_mehrere …) prüft das Modell: nur wenn leicht umkehrbar (Licht, Steckdose) ohne Freigabe.
var riskyWords = map[string]bool{
	"delete": true, "remove": true, "destroy": true, "drop": true, "purge": true, "wipe": true, "format": true,
	"erase": true, "loeschen": true, "entfernen": true, "reset": true, "rollback": true, "restore": true,
	"wiederherstellen": true, "move": true, "rename": true, "overwrite": true, "write": true,
}

// riskyCommand: Befehlszeilen, die immer eine Freigabe brauchen – Löschen/Vernichten, Datenträger, erzwungenes Git,
// Schleifen und Platzhalter (Sammelbefehle), Umleitungen in Dateien.
var riskyCommand = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`(^|[\s;&|(])(rm|rmdir|shred|dd|wipefs|fdisk|sfdisk|parted|truncate|unlink|srm)\b`,
	`\bmkfs`, `\b(destroy|purge|autoremove|prune|delete|drop)\b`, `\bremove\b`,
	`\bgit\s+(push\s+.*(-f|--force)|reset\s+--hard|clean\b)`,
	`\b(for|while|until|xargs|parallel)\b`, `\*`, `(^|[^0-9&>])>{1,2}\s*[^&\s]`, `\btee\b`,
	`\b(all|alle)\b`, `--all\b`,
}, "|"))

func riskyStep(tool string, input json.RawMessage) bool {
	switch tool {
	case "Write", "Edit", "MultiEdit", "NotebookEdit":
		return true
	case "Bash":
		var in struct {
			Command string `json:"command"`
		}
		json.Unmarshal(input, &in)
		return in.Command == "" || riskyCommand.MatchString(in.Command)
	}
	if strings.HasPrefix(tool, "mcp__") {
		parts := strings.SplitN(tool, "__", 3)
		if len(parts) == 3 {
			for _, w := range strings.FieldsFunc(strings.ToLower(parts[2]), func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
				if riskyWords[w] {
					return true
				}
			}
		}
		// Befehl in VM/Container über Proxmox: gleiche Regeln wie Bash.
		var in struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(input, &in) == nil && in.Command != "" && riskyCommand.MatchString(in.Command) {
			return true
		}
		return false
	}
	return true // unbekannte eingebaute Werkzeuge: immer fragen
}

// matchesTask fragt den Server (Entscheidungsmodell), ob ein ändernder Schritt genau dem Auftrag entspricht;
// gemerkt je Auftrag und Aufruf.
func (a *Agent) matchesTask(task, tool string, input json.RawMessage) bool {
	if riskyStep(tool, input) {
		return false
	}
	key := task + "\x00" + tool + "\x00" + string(input)
	a.mu.Lock()
	v, ok := a.matchCache[key]
	a.mu.Unlock()
	if ok {
		return v
	}
	body, _ := json.Marshal(map[string]string{"auftrag": task, "werkzeug": tool, "eingabe": geheim.Mask(string(input))})
	req, _ := http.NewRequest("POST", a.cfg.URL+"/api/agent/geraet/passt", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var out struct {
		Match bool `json:"passt"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out) != nil {
		return false
	}
	a.mu.Lock()
	if a.matchCache == nil || len(a.matchCache) > 500 {
		a.matchCache = map[string]bool{}
	}
	a.matchCache[key] = out.Match
	a.mu.Unlock()
	if out.Match {
		log.Printf("Auftrag %s: passt zum Auftrag laut Entscheidungsmodell: %s %s", task, tool, clip(string(input), 200))
	}
	return out.Match
}
