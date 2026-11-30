package agent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Freigabe-Regeln: lesende Werkzeuge und Befehle laufen sofort, alles andere (Neustarts, Updates, Schreiben,
// Unbekanntes) hält der Agent an, bis der Nutzer es in der Web-App freigibt. Im Zweifel gilt: Freigabe nötig.

// safeTools: eingebaute Werkzeuge ohne Wirkung nach außen.
var safeTools = map[string]bool{
	"Read": true, "Glob": true, "Grep": true, "LS": true, "TodoWrite": true, "WebSearch": true, "WebFetch": true,
	"ToolSearch": true, "Task": true, "Agent": true, "Skill": true, "ListMcpResourcesTool": true, "ReadMcpResourceTool": true,
}

// safeMCPPrefixes: lesende MCP-Werkzeuge (Präfix des Namens).
var safeMCPPrefixes = []string{
	"mcp__proxmox__get_", "mcp__proxmox__list_", "mcp__proxmox__poll_job",
	"mcp__memory-suche__", "mcp__obsidian__vault_read", "mcp__obsidian__vault_list", "mcp__obsidian__search_",
	"mcp__obsidian__vault_get_document_map", "mcp__obsidian__tag_list",
	"mcp__pebble__notiz_lesen", "mcp__pebble__notizen_suchen", "mcp__pebble__listen_uebersicht",
	"mcp__pebble__listen_struktur", "mcp__pebble__punkt_lesen", "mcp__pebble__termine", "mcp__pebble__sendungen",
	"mcp__shelly__struktur", "mcp__shelly__geraete_liste", "mcp__shelly__geraet_status", // struktur + struktur_aktualisieren
}

// readOnlyMCPName: MCP-Werkzeug, dessen Name nur aus lesenden Wörtern besteht (get_status, list_devices,
// geraete_liste, notiz_lesen …). Ein einziges unbekanntes oder ändernd klingendes Wort → nicht lesend.
func readOnlyMCPName(tool string) bool {
	parts := strings.SplitN(tool, "__", 3)
	if len(parts) != 3 || parts[2] == "" {
		return false
	}
	words := strings.FieldsFunc(strings.ToLower(parts[2]), func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	read := false
	for _, w := range words {
		switch {
		case readVerbs[w]:
			read = true
		case readNouns[w]:
		default:
			return false
		}
	}
	return read
}

// readVerbs: Wörter, die ein Lesen ausdrücken (mindestens eins muss vorkommen).
var readVerbs = map[string]bool{
	"get": true, "list": true, "read": true, "search": true, "find": true, "query": true, "show": true, "describe": true,
	"status": true, "info": true, "lesen": true, "suchen": true, "liste": true, "uebersicht": true, "struktur": true,
	"stand": true, "anzeigen": true, "zeigen": true, "pruefen": true, "check": true, "count": true, "stats": true,
}

// readNouns: neutrale Wörter, die neben einem Lese-Wort stehen dürfen (Gegenstand, Bereich).
var readNouns = map[string]bool{
	"geraet": true, "geraete": true, "device": true, "devices": true, "notiz": true, "notizen": true, "punkt": true,
	"punkte": true, "listen": true, "termine": true, "sendungen": true, "node": true, "nodes": true, "vm": true,
	"vms": true, "container": true, "containers": true, "storage": true, "file": true, "files": true, "log": true,
	"logs": true, "all": true, "by": true, "id": true, "name": true, "index": true, "config": true, "details": true,
	"tags": true, "events": true, "items": true, "users": true, "user": true, "raum": true, "raeume": true, "memory": true,
}

// safeCommands: Befehle, die nur lesen (ohne Unterbefehl-Prüfung).
var safeCommands = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "grep": true, "egrep": true, "zgrep": true, "wc": true, "df": true,
	"du": true, "free": true, "uptime": true, "uname": true, "hostname": true, "hostnamectl": true, "whoami": true, "id": true,
	"date": true, "ps": true, "pgrep": true, "ip": true, "ss": true, "netstat": true, "dig": true, "nslookup": true,
	"host": true, "journalctl": true, "dmesg": true, "lsblk": true, "findmnt": true, "which": true, "type": true,
	"file": true, "stat": true, "echo": true, "printf": true, "true": true, "sort": true, "uniq": true, "cut": true,
	"jq": true, "tr": true, "sensors": true, "lscpu": true, "lsof": true, "nproc": true, "last": true, "w": true,
	"who": true, "getent": true, "readlink": true, "realpath": true, "basename": true, "dirname": true, "test": true,
	"[": true, "tree": true, "column": true, "diff": true, "md5sum": true, "sha256sum": true, "cd": true, "pwd": true,
	"pveversion": true, "zcat": true, "timedatectl": true, "lsusb": true, "lspci": true, "systemd-analyze": true,
	"sleep": true,
}

// safeSub: Befehle, bei denen nur bestimmte Unterbefehle lesen.
var safeSub = map[string][]string{
	"systemctl": {"status", "is-active", "is-enabled", "is-failed", "list-units", "list-timers", "list-unit-files", "show", "cat", "--failed"},
	"apt":       {"list", "show", "policy", "search"},
	"apt-cache": {"policy", "show", "search", "depends", "rdepends"},
	"pct":       {"list", "status", "config", "listsnapshot", "pending"},
	"qm":        {"list", "status", "config", "listsnapshot", "pending"},
	"pvesh":     {"get", "ls"},
	"pvesm":     {"status", "list"},
	"docker":    {"ps", "images", "logs", "inspect", "version", "info"},
	"git":       {"status", "log", "diff", "show", "rev-parse", "describe"},
	"zpool":     {"status", "list", "iostat"},
	"zfs":       {"list", "get"},
	"dpkg":      {"-l", "-s", "-L", "--list", "--status", "--get-selections"},
	"ufw":       {"status"},
	"crontab":   {"-l"},
}

// Decision: Ergebnis der Prüfung eines Werkzeugaufrufs.
type Decision struct {
	Safe   bool
	Reason string // für Freigabe-Anfrage: was genau passieren soll
}

// Classify prüft einen Werkzeugaufruf (Name und Eingabe aus dem PreToolUse-Hook); allowed: vom Nutzer ohne Freigabe
// erlaubte Befehle (Anfang der Befehlszeile, nur einzelne Befehle ohne Verkettung oder Umleitung).
func Classify(tool string, input json.RawMessage, allowed ...string) Decision {
	if safeTools[tool] {
		return Decision{Safe: true}
	}
	// Befehl in einer VM/einem Container über Proxmox: lesend, wenn der Befehl selbst lesend ist.
	if tool == "mcp__proxmox__execute_vm_command" || tool == "mcp__proxmox__execute_container_command" {
		var in struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(input, &in) == nil && safeWith(in.Command, allowed) {
			return Decision{Safe: true}
		}
	}
	if strings.HasPrefix(tool, "mcp__") {
		for _, p := range safeMCPPrefixes {
			if strings.HasPrefix(tool, p) {
				return Decision{Safe: true}
			}
		}
		if readOnlyMCPName(tool) {
			return Decision{Safe: true}
		}
		return Decision{Reason: fmt.Sprintf("%s %s", strings.TrimPrefix(tool, "mcp__"), compact(input))}
	}
	if tool == "Bash" {
		var in struct {
			Command     string `json:"command"`
			Description string `json:"description"`
		}
		json.Unmarshal(input, &in)
		if safeWith(in.Command, allowed) {
			return Decision{Safe: true}
		}
		r := "Befehl: " + in.Command
		if in.Description != "" {
			r = in.Description + "\n" + r
		}
		return Decision{Reason: r}
	}
	return Decision{Reason: fmt.Sprintf("%s %s", tool, compact(input))}
}

// allowedCommand: ein einzelner Befehl, der mit einem erlaubten Anfang beginnt (Wortgrenze dahinter).
func allowedCommand(cmd string, allowed []string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" || len(allowed) == 0 || strings.ContainsAny(cmd, ";|&`><\n") || strings.Contains(cmd, "$(") {
		return false
	}
	for _, p := range allowed {
		p = strings.TrimSpace(p)
		if p != "" && (cmd == p || strings.HasPrefix(cmd, p+" ")) {
			return true
		}
	}
	return false
}

func compact(in json.RawMessage) string {
	s := strings.TrimSpace(string(in))
	if len(s) > 1500 {
		s = s[:1500] + " …"
	}
	return s
}

// SafeCommand: true nur, wenn jeder Teil der Befehlszeile ein lesender Befehl ist.
func SafeCommand(cmd string) bool { return safeWith(cmd, nil) }

// safeWith: jeder Teil der Befehlszeile ist lesend oder beginnt mit einem vom Nutzer erlaubten Befehl.
func safeWith(cmd string, allowed []string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	// Umleitungen in Dateien, Befehlsersetzung und Hintergrundjobs gelten nie als lesend.
	clean := strings.NewReplacer("2>&1", "", ">/dev/null", "", "> /dev/null", "", "2>/dev/null", "", "2> /dev/null", "").Replace(cmd)
	if strings.ContainsAny(clean, "`>") || strings.Contains(clean, "$(") || strings.Contains(clean, "<(") {
		return false
	}
	parts, ok := splitCommands(clean)
	if !ok {
		return false
	}
	for _, p := range parts {
		if !safeSimple(p, allowed) && !allowedCommand(p, allowed) {
			return false
		}
	}
	return true
}

// splitCommands trennt an ; && || | und Zeilenumbrüchen außerhalb von Anführungszeichen. & allein → nicht lesend.
func splitCommands(s string) ([]string, bool) {
	var parts []string
	var cur strings.Builder
	var quote rune
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
			cur.WriteRune(c)
		case c == '\'' || c == '"':
			quote = c
			cur.WriteRune(c)
		case c == ';' || c == '\n' || c == '|':
			parts = append(parts, cur.String())
			cur.Reset()
			if c == '|' && i+1 < len(rs) && rs[i+1] == '|' {
				i++
			}
		case c == '&':
			if i+1 < len(rs) && rs[i+1] == '&' {
				parts = append(parts, cur.String())
				cur.Reset()
				i++
				continue
			}
			return nil, false
		default:
			cur.WriteRune(c)
		}
	}
	if quote != 0 {
		return nil, false
	}
	parts = append(parts, cur.String())
	out := parts[:0]
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out, len(out) > 0
}

// fields zerlegt einen einfachen Befehl in Wörter (Anführungszeichen entfernt).
func fields(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	in := false
	for _, c := range s {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote, in = c, true
		case c == ' ' || c == '\t':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(c)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

func safeSimple(p string, allowed []string) bool {
	w := fields(p)
	// Umgebungsvariablen vorneweg und sudo überspringen.
	for len(w) > 0 && (strings.Contains(w[0], "=") || w[0] == "sudo" || w[0] == "-n") {
		w = w[1:]
	}
	if len(w) == 0 {
		return false
	}
	name := w[0]
	args := w[1:]
	switch name {
	case "ssh":
		return safeSSH(args, allowed)
	case "sed":
		for _, a := range args {
			if strings.HasPrefix(a, "-i") || a == "--in-place" {
				return false
			}
		}
		return true
	case "find":
		for _, a := range args {
			if a == "-delete" || strings.HasPrefix(a, "-exec") || strings.HasPrefix(a, "-ok") || a == "-fprint" {
				return false
			}
		}
		return true
	case "curl":
		for _, a := range args {
			if a == "-X" || strings.HasPrefix(a, "--request") || strings.HasPrefix(a, "-d") || strings.HasPrefix(a, "--data") ||
				a == "-F" || strings.HasPrefix(a, "--form") || a == "-T" || strings.HasPrefix(a, "--upload") ||
				a == "-o" || a == "-O" || strings.HasPrefix(a, "--output") || strings.HasPrefix(a, "--remote-name") {
				return false
			}
		}
		return true
	case "ping":
		return containsArg(args, "-c")
	case "top":
		return containsArg(args, "-b") || containsArg(args, "-bn1")
	case "awk":
		return !strings.Contains(p, "system") && !strings.Contains(p, "print >") && !strings.Contains(p, "|")
	case "apt-get":
		return containsArg(args, "-s") || containsArg(args, "--simulate") || containsArg(args, "--dry-run")
	case "mount":
		return len(args) == 0
	case "journalctl":
		return !anyPrefix(args, "--vacuum", "--rotate", "--flush", "--relinquish", "--setup-keys")
	case "date":
		return !anyPrefix(args, "-s", "--set")
	case "sort":
		return !anyPrefix(args, "-o", "--output")
	case "hostnamectl", "timedatectl":
		return !anyPrefix(args, "set-")
	case "ip":
		return !containsAny(args, "add", "del", "delete", "set", "flush", "change", "replace", "append", "exec", "netns")
	case "uniq":
		return len(nonFlags(args)) <= 1
	}
	if safeCommands[name] {
		return true
	}
	if subs, ok := safeSub[name]; ok {
		sub := firstNonFlag(args)
		if name == "dpkg" || name == "crontab" || (name == "systemctl" && sub == "") {
			sub = firstArg(args)
		}
		for _, s := range subs {
			if sub == s {
				return true
			}
		}
		if name == "docker" && sub == "compose" {
			rest := args[1:]
			s := firstNonFlag(rest)
			return s == "ps" || s == "logs" || s == "config" || s == "ls"
		}
		if name == "systemctl" && containsArg(args, "--failed") {
			return true
		}
	}
	return false
}

// safeSSH: ssh [Optionen] ziel befehl … – lesend (oder erlaubt), wenn der entfernte Befehl es ist.
func safeSSH(args []string, allowed []string) bool {
	withValue := map[string]bool{"-p": true, "-i": true, "-l": true, "-o": true, "-F": true, "-J": true, "-c": true}
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		if withValue[args[i]] {
			i++
		}
		i++
	}
	if i >= len(args)-1 {
		return false // keine Sitzung ohne Befehl
	}
	return safeWith(strings.Join(args[i+1:], " "), allowed)
}

func anyPrefix(args []string, prefixes ...string) bool {
	for _, a := range args {
		for _, p := range prefixes {
			if strings.HasPrefix(a, p) {
				return true
			}
		}
	}
	return false
}

func containsAny(args []string, words ...string) bool {
	for _, w := range words {
		if containsArg(args, w) {
			return true
		}
	}
	return false
}

func nonFlags(args []string) []string {
	var out []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			out = append(out, a)
		}
	}
	return out
}

func containsArg(args []string, a string) bool {
	for _, x := range args {
		if x == a {
			return true
		}
	}
	return false
}

func firstNonFlag(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}
