package app

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// Leiste unten in der Web-App: drei Plätze, je Nutzer (für alle Geräte, kv „leiste“). Ein Platz trägt den Schlüssel
// eines Links aus dem Seitenmenü oder ist leer (""). Die Web-App bekommt den Stand mit GET /api/zaehler und
// speichert ihn mit PUT /api/leiste.

const (
	leisteKey       = "leiste"
	leistePlaetze   = 3
	leisteGruppePre = "gruppe:"
)

// Schlüssel: art:<Verlauf-Filter>, listen, seite:<Seite>, gruppe:<Name> („-“ = Listen ohne Gruppe).
var leisteRe = regexp.MustCompile(`^(art:(alles|diktat|termin|planung|sendung|aktion|fragen)|listen|seite:(status|gedaechtnis|tags|kosten|papierkorb|update|backups|nutzer|konto|leiste)|gruppe:[^\x00-\x1f]{1,60})$`)

func leisteGueltig(plaetze []string) bool {
	if len(plaetze) != leistePlaetze {
		return false
	}
	seen := map[string]bool{}
	for _, p := range plaetze {
		if p == "" {
			continue
		}
		k := strings.ToLower(p)
		if !leisteRe.MatchString(p) || seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}

// leiste liefert die drei Plätze; ohne eigene Wahl die Vorgabe Notizen, Alle Listen, Einstellung der Leiste.
func (a *App) leiste() ([]string, error) {
	v, err := a.DB.Get(leisteKey)
	if err != nil {
		return nil, err
	}
	if v == "" {
		return []string{"art:diktat", "listen", "seite:leiste"}, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) leisteSave(plaetze []string) error {
	data, err := json.Marshal(plaetze)
	if err != nil {
		return err
	}
	return a.DB.Set(leisteKey, string(data))
}

// leisteGroup zieht eine umbenannte Gruppe in der Leiste nach; name = "" (aufgelöst) macht ihren Platz frei.
func (a *App) leisteGroup(old, name string) error {
	plaetze, err := a.leiste()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(plaetze, func(p string) bool { return strings.EqualFold(p, leisteGruppePre+old) })
	if i < 0 {
		return nil
	}
	plaetze[i] = ""
	if name != "" {
		plaetze[i] = leisteGruppePre + name
	}
	return a.leisteSave(plaetze)
}

func (a *App) handleLeisteSave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Plaetze []string `json:"plaetze"`
	}
	if readJSON(r, &in) != nil || !leisteGueltig(in.Plaetze) {
		writeErr(w, 400, "ungueltig", "Leiste ungültig")
		return
	}
	if err := a.leisteSave(in.Plaetze); err != nil {
		writeErr(w, 500, "speicher", "Speichern fehlgeschlagen")
		return
	}
	a.hub.send("leiste")
	writeJSON(w, 200, map[string]any{"plaetze": in.Plaetze})
}
