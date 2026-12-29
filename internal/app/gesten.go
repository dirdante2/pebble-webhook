package app

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"pebble-webhook/internal/openai"
	"pebble-webhook/internal/store"
)

// Belegung der zwei Ring-Gesten, je Nutzer (kv „gesten“): jeder Geste ist mindestens eine Aktion zugeordnet. Bei
// einer einzigen gilt sie fest, bei mehreren wählt die KI die wahrscheinlichste, wobei die Reihenfolge mitzählt (oben
// = bevorzugt); was keiner Geste zugeordnet ist, ist
// inaktiv. Ohne eigene Belegung gelten TRIGGER_SINGLE/TRIGGER_DOUBLE aus der Einrichtung.

const gestureKey = "gesten"

// gestureKinds: alle Aktionen in der Reihenfolge der Oberfläche.
var gestureKinds = []string{"diktat", "termin", "planung", "aktion"}

// noteKinds: was die Auswertung einer Notiz ohne Vorgabe einer Geste wählen darf (Web-App, Mail, Altbestand).
var noteKinds = []string{"diktat", "termin", "aktion"}

type gestures struct {
	Hold      []string `json:"halten"`       // single-click-hold
	ClickHold []string `json:"klick_halten"` // double-click-hold
}

// gestureDefault: Belegung aus dem früheren Einzelwert – „diktat“ erkannte Termine und Aktionen schon immer mit.
func gestureDefault(mode string) []string {
	if mode == "planung" {
		return []string{"planung"}
	}
	return slices.Clone(noteKinds)
}

func (a *App) gestures() (gestures, error) {
	v, err := a.DB.Get(gestureKey)
	if err != nil {
		return gestures{}, err
	}
	if v == "" {
		return gestures{Hold: gestureDefault(a.Cfg.TriggerSingle), ClickHold: gestureDefault(a.Cfg.TriggerDouble)}, nil
	}
	var g gestures
	err = json.Unmarshal([]byte(v), &g)
	return g, err
}

// gestureValid: nur bekannte Aktionen, keine doppelt, mindestens eine.
func gestureValid(kinds []string) bool {
	seen := map[string]bool{}
	for _, k := range kinds {
		if seen[k] || !slices.Contains(gestureKinds, k) {
			return false
		}
		seen[k] = true
	}
	return len(kinds) > 0
}

// gestureMode: Art, unter der die Aufnahme ankommt. Steht Planung neben anderen, entscheidet erst die Auswertung.
func gestureMode(kinds []string) string {
	if len(kinds) == 1 && kinds[0] == "planung" {
		return "planung"
	}
	return "diktat"
}

// jobGestureKey: KV-Schlüssel der Belegung, mit der eine Aufnahme ankam (spätere Umbelegung ändert sie nicht).
func jobGestureKey(jobID string) string { return "geste:" + jobID }

func (a *App) saveJobGesture(j *store.Job, kinds []string) error {
	if j.Mode != "diktat" {
		return nil
	}
	return a.DB.Set(jobGestureKey(j.ID), strings.Join(kinds, ","))
}

// jobKinds: zulässige Aktionen einer Notiz. Eine Anweisung des Nutzers hebt die Vorgabe der Geste auf; zur Planung
// wird nur eine noch nie ausgewertete Notiz. ranked = Reihenfolge der Geste zählt mit. noAgent = „Aktion“ war die einzige Möglichkeit, der Agent fehlt aber.
func (a *App) jobKinds(j *store.Job, evaluated, instructed bool) (kinds []string, ranked, noAgent bool, err error) {
	kinds = noteKinds
	v, err := a.DB.Get(jobGestureKey(j.ID))
	if err != nil {
		return nil, false, false, err
	}
	if v != "" && !instructed {
		kinds, ranked = strings.Split(v, ","), true
	}
	ready := a.agentReady() && j.Source != "mail"
	var out []string
	for _, k := range kinds {
		if (k == "aktion" && !ready) || (k == "planung" && evaluated) {
			continue
		}
		out = append(out, k)
	}
	if len(out) == 0 {
		return []string{"diktat"}, false, slices.Contains(kinds, "aktion"), nil
	}
	return out, ranked && len(out) > 1, false, nil
}

const planningRule = `
- art "planung": Die Notiz beschreibt ein Vorhaben oder eine Frage, zu der der Nutzer eine gründliche Recherche mit Antwort möchte (Kaufberatung, Vergleich, Reise, Projekt, „finde heraus …“, „plane …“, „was brauche ich für …“), oder sie setzt eine solche Planung fort („weiter mit …“). Nicht bei Gedanken, Merkpunkten, einzelnen Aufgaben oder Dingen für eine Liste. Bei planung: liste, gruppe und punkte leer, kein termin.`

// kindHint: Vorgabe der Geste für die Auswertung („“ = keine Einschränkung gegenüber einer gewöhnlichen Notiz).
func kindHint(kinds []string, ranked bool) string {
	if !ranked && slices.Contains(kinds, "diktat") && slices.Contains(kinds, "termin") {
		return ""
	}
	out := "\n\nVorgabe des Nutzers (Taste am Ring, geht vor): art ist nur eine von " + strings.Join(artsOf(kinds), ", ") +
		" – die wahrscheinlichste davon wählen."
	if ranked {
		var names []string
		for _, k := range kinds {
			names = append(names, strings.Join(artsOf([]string{k}), "/"))
		}
		out += " Reihenfolge nach Vorliebe des Nutzers: " + strings.Join(names, " > ") +
			". Passen mehrere ähnlich gut, die weiter vorn nehmen; passt eine weiter hinten deutlich besser, diese."
	}
	return out
}

// rankFactor: Gewicht je Platz weiter unten in der Spalte. Entscheidet knappe Fälle, überstimmt keine klaren.
const rankFactor = 0.8

// rankChoice rechnet die Reihenfolge der Geste in die Antwort des Entscheidungsmodells ein: jede Wahrscheinlichkeit
// mal rankFactor^Platz, neu normiert. Die Sicherheit ändert sich im selben Verhältnis. Ohne Wahrscheinlichkeiten
// bleibt die Antwort, wie sie ist.
func rankChoice(ans openai.DecisionAnswer, kinds []string) (string, float64) {
	base := ans.Probabilities[ans.Choice]
	if base <= 0 {
		return ans.Choice, ans.Confidence
	}
	best, top, sum, weight := ans.Choice, -1.0, 0.0, 1.0
	for _, k := range kinds {
		if k == "diktat" {
			k = "notiz"
		}
		p := ans.Probabilities[k] * weight
		weight *= rankFactor
		sum += p
		if p > top {
			best, top = k, p
		}
	}
	if sum <= 0 {
		return ans.Choice, ans.Confidence
	}
	return best, min(1, ans.Confidence*(top/sum)/base)
}

// artsOf: Arten der Auswertung zu den Aktionen.
func artsOf(kinds []string) []string {
	var out []string
	for _, k := range kinds {
		if k == "diktat" {
			out = append(out, "notiz", "listenpunkt")
		} else {
			out = append(out, k)
		}
	}
	return out
}

// dictationSetup: Anweisung und Schema der Auswertung für die zulässigen Aktionen.
func dictationSetup(kinds []string) (string, map[string]any) {
	instr := dictationInstructions
	if slices.Contains(kinds, "aktion") {
		instr += agentActionRule
	}
	if slices.Contains(kinds, "planung") {
		instr += planningRule
	}
	props := map[string]any{}
	for k, v := range dictationSchema["properties"].(map[string]any) {
		props[k] = v
	}
	props["art"] = map[string]any{"type": "string", "enum": artsOf(kinds)}
	schema := map[string]any{}
	for k, v := range dictationSchema {
		schema[k] = v
	}
	schema["properties"] = props
	return instr, schema
}

// toPlanning macht aus der noch nicht ausgewerteten Notiz eine Planungsrunde; der Worker ordnet sie danach zu und
// recherchiert. Die bisherigen Kosten zählen nicht auf das Limit der Recherche. Die Aufnahme zieht beim nächsten
// Start in den Ordner der Planungen um (sortAudio).
func (a *App) toPlanning(j *store.Job) error {
	addCost(&j.CostAux, j.CostUSD)
	j.CostUSD, j.Mode = nil, "planung"
	if err := a.DB.SetRecordingMode(j.ID, j.Mode); err != nil {
		return err
	}
	logf("Auftrag %s: als Planung erkannt", j.ID)
	return nil
}

// handleGestures: GET /api/gesten – Belegung, alle Aktionen und ob der Agent bereit ist.
func (a *App) handleGestures(w http.ResponseWriter, r *http.Request) {
	g, err := a.gestures()
	if err != nil {
		writeErr(w, 500, "speicher", "Datenbankfehler")
		return
	}
	writeJSON(w, 200, map[string]any{"halten": g.Hold, "klick_halten": g.ClickHold, "aktionen": gestureKinds, "agent_bereit": a.agentReady()})
}

// handleGesturesSave: PUT /api/gesten {halten: […], klick_halten: […]}.
func (a *App) handleGesturesSave(w http.ResponseWriter, r *http.Request) {
	var g gestures
	if readJSON(r, &g) != nil || !gestureValid(g.Hold) || !gestureValid(g.ClickHold) {
		writeErr(w, 400, "ungueltig", "Jede Geste braucht mindestens eine Aktion")
		return
	}
	data, _ := json.Marshal(g)
	if err := a.DB.Set(gestureKey, string(data)); err != nil {
		writeErr(w, 500, "speicher", "Speichern fehlgeschlagen")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
