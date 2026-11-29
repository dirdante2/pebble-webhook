package app

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"pebble-webhook/internal/config"
)

// Vorlagen der Modellwahl (OpenRouter): ein Eintrag kann seinen Filter speichern (je Kennzahl mindestens n von 5
// Punkten, Preisstufe höchstens n von 3) und eine Sortierung. Bestes passendes Modell = oberstes nach der Sortierung:
// Qualität (erste Kennzahl des Bereichs: Intelligenz, Treffsicherheit, Bildqualität, Genauigkeit), Preis (günstigstes)
// oder eine andere Kennzahl; bei Gleichstand das günstigere. Gewechselt wird nie selbst – nur vorgeschlagen. Ablauf:
// 1. Wochenlauf (ModelTemplateSchedule, stündlich geprüft, fällig nach 7 Tagen), Knopf „Jetzt prüfen“ oder Änderung
//    der Vorlage auf der Eintragsseite (speichert sofort und prüft neu).
// 2. Katalog bei OpenRouter neu abrufen, Bewertungen holen (nur mit Statistik).
// 3. Je Eintrag mit Vorlage: erfüllt das gewählte Modell die Vorlage nicht mehr oder passt ein anderes besser → Vorschlag.
// 4. Neuer Vorschlag (je Eintrag und Modell einmal) → Push an Admins (Kanal „KI-Modelle“).
// 5. GET /api/ki rechnet die Vorschläge aus den gespeicherten Daten; die Bereichsseite zeigt sie mit Übernehmen/Verwerfen,
//    die Eintragsseite markiert das oberste Modell als „Automatisch“.
// Die Punkte rechnet die Seite genauso (kiKatalog, kiRang, kiStufe, kiPreisStufe, kiBesser in app.js).

const (
	templateCheckKey      = "modell-vorlage-pruefung"
	templateNotifiedKey   = "modell-vorschlag-gemeldet"
	templateCheckInterval = 7 * 24 * time.Hour
)

// ratingKinds: je Bereich die Art der Bewertung und ihre Kennzahlen (erste = Qualität), wie KI_BEWERTUNG in app.js.
var ratingKinds = map[string]struct {
	Kind    string
	Metrics []string
}{
	config.AreaTitle:      {"text", []string{"intelligenz", "token_je_s", "erste_antwort_s"}},
	config.AreaMail:       {"text", []string{"intelligenz", "token_je_s", "erste_antwort_s"}},
	config.AreaDictation:  {"text", []string{"intelligenz", "token_je_s", "erste_antwort_s"}},
	config.AreaResearch:   {"text", []string{"intelligenz", "token_je_s", "erste_antwort_s"}},
	config.AreaDecision:   {"entscheidung", []string{"entscheidung_index", "zeit_je_aufgabe_s"}},
	config.AreaImage:      {"bild", []string{"elo"}},
	config.AreaTranscribe: {"transkription", []string{"wer_index"}},
}

// lowerBetter: Kennzahlen, bei denen weniger besser ist.
var lowerBetter = map[string]bool{"erste_antwort_s": true, "zeit_je_aufgabe_s": true, "wer_index": true}

// priceStages: Zahl der Preisstufen ($, $$, $$$ – KI_STUFEN in app.js).
const priceStages = 3

// templateView: Katalog und Bewertungen eines Bereichs.
type templateView struct {
	cat  *orCatalog
	an   *modelAnalysis
	area string
	rank map[string][]float64
}

func newTemplateView(cat *orCatalog, an *modelAnalysis, area string) *templateView {
	return &templateView{cat: cat, an: an, area: area, rank: map[string][]float64{}}
}

// value: Wert einer Kennzahl (ok = gemessen).
func (v *templateView) value(id, metric string) (float64, bool) {
	if v.an == nil {
		return 0, false
	}
	raw, ok := v.an.Models[id][ratingKinds[v.area].Kind][metric]
	if !ok {
		return 0, false
	}
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		return 0, false
	}
	return f, true
}

func (v *templateView) rated(id string) bool {
	if v.an == nil {
		return false
	}
	return len(v.an.Models[id][ratingKinds[v.area].Kind]) > 0
}

// models: Modelle zur Auswahl (kiKatalog): gibt es Bewertungen, nur die bewerteten (chosen bleibt dabei).
func (v *templateView) models(chosen string) []orModel {
	all := v.cat.areasOrNil()[v.area]
	if v.an == nil || len(ratingKinds[v.area].Metrics) == 0 {
		return all
	}
	var with []orModel
	rated := false
	for _, m := range all {
		if r := v.rated(m.ID); r || m.ID == chosen {
			with = append(with, m)
			rated = rated || r
		}
	}
	if !rated {
		return all
	}
	return with
}

// ranking: gemessene Werte einer Kennzahl über alle Modelle zur Auswahl (kiRang).
func (v *templateView) ranking(metric string) []float64 {
	if r, ok := v.rank[metric]; ok {
		return r
	}
	var r []float64
	for _, m := range v.models("") {
		if x, ok := v.value(m.ID, metric); ok {
			r = append(r, x)
		}
	}
	v.rank[metric] = r
	return r
}

// stage: Punkte 1–5 (kiStufe) – Anteil der Modelle, die schlechter oder gleich sind.
func (v *templateView) stage(metric string, x float64) int {
	r := v.ranking(metric)
	if len(r) < 2 {
		return 3
	}
	n := 0
	for _, y := range r {
		if (lowerBetter[metric] && x <= y) || (!lowerBetter[metric] && x >= y) {
			n++
		}
	}
	return max(1, min(5, int(math.Ceil(float64(n)/float64(len(r))*5))))
}

// priceStage: Preisstufe 1–3 nach Preisrang unter den Modellen zur Auswahl (kiPreisStufe); 0 = nicht im Katalog.
func (v *templateView) priceStage(id string) int {
	list := v.models(id)
	for k, m := range list {
		if m.ID == id {
			if len(list) < 2 {
				return 0
			}
			return min(priceStages, k*priceStages/len(list)+1)
		}
	}
	return 0
}

// fits: passt ein Modell zu Datenschutz und Vorlage? Ohne Bewertungen zählen nur Datenschutz und Preis.
func (v *templateView) fits(m orModel, e config.AIEntry) bool {
	if e.Private && !m.ZDR {
		return false
	}
	t := e.Template
	if t.PriceMax > 0 && v.priceStage(m.ID) > t.PriceMax {
		return false
	}
	if v.an == nil {
		return true
	}
	for k, n := range t.Min {
		if n <= 0 {
			continue
		}
		x, ok := v.value(m.ID, k)
		if !ok || v.stage(k, x) < n {
			return false
		}
	}
	return true
}

// sortMetric: Kennzahl der Sortierung ("" = Preis). Unbekannte Kennzahl oder Qualität = erste Kennzahl des Bereichs.
func (v *templateView) sortMetric(sort string) string {
	ms := ratingKinds[v.area].Metrics
	if sort == "preis" || len(ms) == 0 {
		return ""
	}
	for _, m := range ms {
		if m == sort {
			return m
		}
	}
	return ms[0]
}

// better: ist a besser als b nach der Sortierung (Kennzahl: gemessen vor nicht gemessen; Preis: weiter vorn im
// Katalog, der nach Preis aufsteigend sortiert ist)? Gleichstand = nein.
func (v *templateView) better(a, b orModel, sort string) bool {
	metric := v.sortMetric(sort)
	if metric == "" {
		return v.priceIndex(a.ID) < v.priceIndex(b.ID)
	}
	if v.an == nil {
		return false
	}
	x, okA := v.value(a.ID, metric)
	y, okB := v.value(b.ID, metric)
	switch {
	case !okA:
		return false
	case !okB:
		return true
	case lowerBetter[metric]:
		return x < y
	default:
		return x > y
	}
}

// priceIndex: Platz im Katalog des Bereichs (nach Preis aufsteigend); nicht enthalten = ganz hinten.
func (v *templateView) priceIndex(id string) int {
	all := v.cat.areasOrNil()[v.area]
	for k, m := range all {
		if m.ID == id {
			return k
		}
	}
	return len(all)
}

// modelSuggestion: Vorschlag für einen Eintrag.
type modelSuggestion struct {
	Area   string `json:"bereich"`
	Entry  string `json:"eintrag"`
	Access string `json:"zugang"`
	Model  string `json:"modell"`
	Name   string `json:"name"`
	Reason string `json:"grund"` // fehlt | passt_nicht | besser
}

// suggest: Vorschlag für einen Eintrag mit Vorlage (nil = das gewählte Modell ist das beste passende).
func suggest(cat *orCatalog, an *modelAnalysis, area string, e config.AIEntry) *modelSuggestion {
	if e.Template.Empty() || cat == nil {
		return nil
	}
	v := newTemplateView(cat, an, area)
	var best, current *orModel
	for _, m := range v.models(e.Model) {
		if m.ID == e.Model {
			current = &m
		}
		if !v.fits(m, e) {
			continue
		}
		// Liste ist nach Preis aufsteigend: bei Gleichstand bleibt das günstigere.
		if best == nil || v.better(m, *best, e.Template.Sort) {
			best = &m
		}
	}
	if best == nil || best.ID == e.Model {
		return nil
	}
	reason := "besser"
	switch {
	case current == nil:
		reason = "fehlt"
	case !v.fits(*current, e):
		reason = "passt_nicht"
	case !v.better(*best, *current, e.Template.Sort):
		return nil // passt und ist gleich gut
	}
	return &modelSuggestion{Area: area, Entry: e.ID, Access: e.Access, Model: best.ID, Name: best.Name, Reason: reason}
}

// modelSuggestions: offene Vorschläge aller OpenRouter-Einträge mit Vorlage (ohne verworfene).
func (s *System) modelSuggestions(cat *orCatalog, an *modelAnalysis) []modelSuggestion {
	ai := s.KI().AI
	var out []modelSuggestion
	for _, area := range config.AIAreas {
		for _, e := range ai.Areas[area] {
			if acc := ai.Access(e.Access); acc == nil || acc.Kind != "openrouter" {
				continue
			}
			if x := suggest(cat, an, area, e); x != nil && x.Model != e.Dismissed {
				out = append(out, *x)
			}
		}
	}
	return out
}

// hasTemplates: ein OpenRouter-Eintrag trägt eine Vorlage.
func (s *System) hasTemplates() bool {
	ai := s.KI().AI
	for _, list := range ai.Areas {
		for _, e := range list {
			if acc := ai.Access(e.Access); acc != nil && acc.Kind == "openrouter" && !e.Template.Empty() {
				return true
			}
		}
	}
	return false
}

// checkTemplates: Katalog und Bewertungen neu holen, Vorschläge rechnen, neue an Admins melden. quiet (nach Änderung
// der Vorlage auf der Seite): gespeicherten Katalog nutzen und ohne Push – der Admin sieht den Vorschlag ja gerade.
func (s *System) checkTemplates(ctx context.Context, quiet bool) []modelSuggestion {
	s.DB.Set(templateCheckKey, time.Now().UTC().Format(time.RFC3339))
	cat := ensureORCatalog(ctx, s.DB, !quiet)
	list := s.modelSuggestions(cat, s.ensureModelAnalysis(ctx))
	s.notifySuggestions(list, !quiet)
	return list
}

// notifySuggestions: Push je neuem Vorschlag (Eintrag + Modell) einmal; gemerkt in kv (ohne push nur gemerkt).
func (s *System) notifySuggestions(list []modelSuggestion, push bool) {
	done := map[string]string{}
	if raw, _ := s.DB.Get(templateNotifiedKey); raw != "" {
		json.Unmarshal([]byte(raw), &done)
	}
	next := map[string]string{}
	for _, x := range list {
		next[x.Entry] = x.Model
		if done[x.Entry] == x.Model || !push {
			continue
		}
		page := x.Area
		if page == config.AreaResearch {
			page = "webrecherche"
		}
		for _, app := range s.Apps() {
			if u, err := s.DB.User(app.UserID); err == nil && u.Admin() {
				app.notify(config.NotifyModels, app.T("Besseres KI-Modell"), app.Tf("Vorschlag für %s: %s", app.T(areaTitle[x.Area]), x.Name), "/status/ki/"+page+"/"+x.Access)
			}
		}
	}
	raw, _ := json.Marshal(next)
	if err := s.DB.Set(templateNotifiedKey, string(raw)); err != nil {
		logf("KI: Vorschläge merken: %v", err)
	}
}

// loadedORCatalog: Katalog aus der Antwort von GET /api/ki (nil bleibt nil).
func loadedORCatalog(v any) *orCatalog {
	c, _ := v.(*orCatalog)
	return c
}

// areaTitle: Name des Bereichs in der Meldung.
var areaTitle = map[string]string{config.AreaTranscribe: "Transkription", config.AreaTitle: "Kurztitel", config.AreaMail: "E-Mail lesen",
	config.AreaDictation: "Auswertung & Sortierung", config.AreaResearch: "Webrecherche", config.AreaImage: "Bilder", config.AreaDecision: "Entscheidung"}

// ModelTemplateSchedule: prüft stündlich, ob die Wochenprüfung der Vorlagen fällig ist.
func (s *System) ModelTemplateSchedule(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.templateTick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *System) templateTick(ctx context.Context, now time.Time) {
	if !s.hasOpenRouter() || !s.hasTemplates() {
		return
	}
	if last, _ := s.DB.Get(templateCheckKey); last != "" {
		if t, err := time.Parse(time.RFC3339, last); err == nil && now.Sub(t) < templateCheckInterval {
			return
		}
	}
	list := s.checkTemplates(ctx, false)
	logf("KI: Vorlagen der Modellwahl geprüft (%d Vorschläge)", len(list))
}

// handleTemplateCheck: POST /api/ki/vorlagen-pruefen – sofort prüfen (Daten neu holen, neue Vorschläge melden);
// ?still=1 nach Änderung der Vorlage: gespeicherte Daten, ohne Push.
func (s *System) handleTemplateCheck(w http.ResponseWriter, r *http.Request) {
	if !s.hasOpenRouter() {
		writeErr(w, 400, "ungueltig", "Kein OpenRouter-Zugang")
		return
	}
	list := s.checkTemplates(r.Context(), r.URL.Query().Get("still") == "1")
	if list == nil {
		list = []modelSuggestion{}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "vorschlaege": list})
}
