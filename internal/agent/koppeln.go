package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// DefaultEnvFile: env-Datei des Agenten im Konto, unter dem er läuft.
func DefaultEnvFile() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "pebble-agent", "env")
}

// Pair koppelt den Agenten mit dem Kurz-Code aus der Web-App (Benutzer → Agent → „Agent koppeln“) und schreibt
// Adresse und Token in die env-Datei (übrige Zeilen bleiben). Legt den Arbeitsordner an, sucht claude.
func Pair(address, code, envFile string) error {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	if !strings.HasPrefix(address, "https://") && !strings.HasPrefix(address, "http://") {
		address = "https://" + address
	}
	host, _ := os.Hostname()
	body, _ := json.Marshal(map[string]string{"code": strings.TrimSpace(code), "name": host})
	req, _ := http.NewRequest("POST", address+"/api/agent/geraet/koppeln", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct {
		Token   string `json:"token"`
		Address string `json:"adresse"`
		Error   string `json:"fehler"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out)
	if resp.StatusCode != 200 || out.Token == "" {
		if out.Error == "" {
			out.Error = resp.Status
		}
		return errors.New(out.Error)
	}
	if out.Address != "" {
		address = strings.TrimRight(out.Address, "/")
	}
	dir := filepath.Dir(envFile)
	work := filepath.Join(dir, "arbeit")
	if err := os.MkdirAll(work, 0o700); err != nil {
		return err
	}
	os.Chmod(dir, 0o700)
	set := map[string]string{"PEBBLE_AGENT_URL": address, "PEBBLE_AGENT_TOKEN": out.Token}
	if old, err := os.ReadFile(envFile); err != nil || !strings.Contains(string(old), "PEBBLE_AGENT_DIR=") {
		set["PEBBLE_AGENT_DIR"] = work
	}
	if c, err := exec.LookPath("claude"); err == nil {
		set["PEBBLE_AGENT_CLAUDE"] = c
	} else if home, _ := os.UserHomeDir(); fileExists(filepath.Join(home, ".local", "bin", "claude")) {
		set["PEBBLE_AGENT_CLAUDE"] = filepath.Join(home, ".local", "bin", "claude")
	}
	if mcp := filepath.Join(dir, "mcp.json"); fileExists(mcp) {
		set["PEBBLE_AGENT_MCP"] = mcp
	}
	if err := writeEnv(envFile, set); err != nil {
		return err
	}
	fmt.Printf("Gekoppelt mit %s – Einstellungen in %s\n", address, envFile)
	if set["PEBBLE_AGENT_CLAUDE"] == "" {
		if old, _ := os.ReadFile(envFile); !strings.Contains(string(old), "PEBBLE_AGENT_CLAUDE=") {
			fmt.Println("Hinweis: claude (Claude Code) nicht gefunden – installieren und anmelden: https://claude.com/claude-code")
		}
	}
	return nil
}

// writeEnv ersetzt die genannten Schlüssel und lässt alle anderen Zeilen stehen (Datei nur für den Besitzer lesbar).
func writeEnv(path string, set map[string]string) error {
	var lines []string
	if old, err := os.ReadFile(path); err == nil {
		for _, l := range strings.Split(strings.TrimRight(string(old), "\n"), "\n") {
			k, _, _ := strings.Cut(l, "=")
			if _, ok := set[strings.TrimSpace(k)]; !ok {
				lines = append(lines, l)
			}
		}
	} else {
		lines = []string{"# Agent der Pebble-Web-App (pebble-agent.service)"}
	}
	for _, k := range []string{"PEBBLE_AGENT_URL", "PEBBLE_AGENT_TOKEN", "PEBBLE_AGENT_DIR", "PEBBLE_AGENT_CLAUDE", "PEBBLE_AGENT_MCP"} {
		if v, ok := set[k]; ok {
			lines = append(lines, k+"="+v)
		}
	}
	tmp := path + ".neu"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
