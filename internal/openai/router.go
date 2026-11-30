package openai

import (
	"context"
	"errors"
	"strings"
	"sync"

	"pebble-webhook/internal/i18n"
)

// ChannelTranscribe: der Channel der Transkription (wie config.ChannelTranscribe); zugleich ihre Prompt-Kennung.
// Alle übrigen Channels erreicht der Router über die Prompt-Zuordnung (Prompts), nie über feste Namen.
const ChannelTranscribe = "transkription"

// Step: ein Eintrag der Reihenfolge eines Bereichs – Zugang, Modell, Preise (USD; Tokens je 1 Mio.) und Monatslimit.
type Step struct {
	ID, Name    string
	Client      *Client
	Model       string
	PriceIn     float64
	PriceCached float64 // Eingabe aus dem Cache; 0 = wie PriceIn
	PriceOut    float64
	PriceSearch float64
	PriceMinute float64
	PriceImage  float64
	Limit       float64 // je Kalendermonat; 0 = ohne
	Effort      string  // Nachdenken je Eintrag (überschreibt die Vorgabe der Anfrage); "" = Vorgabe
	// NoPrices: Cloud-Anbieter ohne eingetragene Preise – Kosten nur, wenn der Anbieter sie meldet, sonst unbekannt.
	NoPrices bool
}

// tokenCost: Kosten nach Tokens (USD); Eingabe aus dem Cache zum Cache-Preis, wenn einer bekannt ist.
func (s *Step) tokenCost(in, cached, out int) float64 {
	pc := s.PriceCached
	if pc <= 0 {
		pc = s.PriceIn
	}
	cached = min(cached, in)
	return (float64(in-cached)*s.PriceIn + float64(cached)*pc + float64(out)*s.PriceOut) / 1e6
}

// costOf: Kosten einer Anfrage – vom Anbieter gemeldet, sonst nach den Preisen des Eintrags; nil = unbekannt.
func (s *Step) costOf(reported *float64, byPrice float64) *float64 {
	if reported != nil {
		v := *reported
		return &v
	}
	if s.NoPrices {
		return nil
	}
	return &byPrice
}

// Usage: eine gelungene KI-Anfrage mit ihrem rohen Verbrauch und den Kosten nach den Preisen, die in dem Moment
// galten (spätere Preisänderungen ändern alte Zeilen nicht). nil = für diese Art Anfrage nicht bekannt.
type Usage struct {
	UserID    int64
	Channel   string // Channel, über den die Anfrage lief (aufwand-mittel, entscheidung …)
	Prompt    string // Prompt-Kennung der Registry (notiz_auswertung, lernlauf …)
	EntryID   string // Eintrag der Reihenfolge des Channels
	Provider  string
	Model     string
	TokensIn  *int
	TokensOut *int
	Searches  int
	Seconds   *float64 // Länge der Aufnahme (Transkription)
	Images    int
	Cost      *float64 // USD
	Answer    string   // Entscheidungsanfragen: kompaktes JSON der Antworten (Schlüssel + Sicherheit)
	Ref       string   // Auftrag (Notiz, Planungsrunde), zu dem die Anfrage gehört; leer = keiner
}

// Ledger hält jede Anfrage fest; daraus ergeben sich die Kosten je Eintrag im laufenden Monat (Monatslimit).
type Ledger interface {
	Spent(id string) float64
	Record(u Usage)
}

// Tag: was der Aufrufer über eine Anfrage weiß (Nutzer, Auftrag) – reist im Context mit bis ins Protokoll.
type Tag struct {
	UserID int64
	Ref    string
}

type tagKey struct{}

// WithTag ergänzt den Context; leere Felder lassen stehen, was schon gesetzt ist.
func WithTag(ctx context.Context, t Tag) context.Context {
	old := TagOf(ctx)
	if t.UserID == 0 {
		t.UserID = old.UserID
	}
	if t.Ref == "" {
		t.Ref = old.Ref
	}
	return context.WithValue(ctx, tagKey{}, t)
}

func TagOf(ctx context.Context) Tag {
	t, _ := ctx.Value(tagKey{}).(Tag)
	return t
}

// ErrLimit: das Monatslimit eines Eintrags ist erreicht.
var ErrLimit = errors.New("Monatslimit erreicht")

// ChainError: kein Eintrag eines Bereichs hat es geschafft; nennt je Eintrag den Grund, Unwrap liefert den letzten.
type ChainError struct {
	Reasons []string
	Last    error
}

func (e *ChainError) Error() string { return strings.Join(e.Reasons, "; ") }
func (e *ChainError) Unwrap() error { return e.Last }

// Router verteilt die Aufrufe auf die Einträge der Channels: jeder Prompt löst über Prompts zu seinem Channel auf,
// dort erledigt es der erste nutzbare Eintrag; scheitert er oder ist sein Monatslimit erreicht, übernimmt der nächste.
type Router struct {
	Channels map[string][]*Step
	Prompts  map[string]string // Prompt-Kennung → Channel (aus der Registry plus Abweichungen)
	Ledger   Ledger
	mu       sync.RWMutex // Channels und Prompts werden beim Speichern unter KI im laufenden Dienst ersetzt
}

// Replace übernimmt Einträge und Prompt-Zuordnung eines neu gebauten Routers; laufende Aufrufe beenden mit den alten.
func (r *Router) Replace(n *Router) {
	r.mu.Lock()
	r.Channels, r.Prompts = n.Channels, n.Prompts
	r.mu.Unlock()
}

func (r *Router) steps(channel string) []*Step {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.Channels[channel]
}

// resolve: der Channel eines Prompts. Eine unbekannte Kennung ist ein Programmierfehler – Fehler statt stillem
// Ausweich-Channel, sonst buchte die Statistik unsichtbar falsch.
func (r *Router) resolve(prompt string) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if c, ok := r.Prompts[prompt]; ok {
		return c, nil
	}
	return "", i18n.Errorf("Unbekannter KI-Prompt „%s“", prompt)
}

// open: Eintrag hat sein Monatslimit noch nicht erreicht.
func (r *Router) open(s *Step) bool {
	return s.Limit <= 0 || r.Ledger == nil || r.Ledger.Spent(s.ID) < s.Limit
}

// record schreibt eine gelungene Anfrage ins Protokoll (auch ohne Kosten: die Tokens zählen trotzdem).
func (r *Router) record(ctx context.Context, s *Step, u Usage) {
	if r.Ledger == nil {
		return
	}
	t := TagOf(ctx)
	u.UserID, u.Ref, u.EntryID, u.Provider, u.Model = t.UserID, t.Ref, s.ID, s.Name, s.Model
	r.Ledger.Record(u)
}

// First: der erste Eintrag eines Channels unter seinem Limit (für Vorab-Rechnungen wie das Suchbudget); nil = keiner.
func (r *Router) First(channel string) *Step {
	for _, s := range r.steps(channel) {
		if r.open(s) {
			return s
		}
	}
	return nil
}

// FirstFor: wie First, aber für den aufgelösten Channel eines Prompts; nil = unbekannter Prompt oder kein Eintrag.
func (r *Router) FirstFor(prompt string) *Step {
	c, err := r.resolve(prompt)
	if err != nil {
		return nil
	}
	return r.First(c)
}

// chain ruft call für die Einträge des Channels der Reihe nach auf, bis einer gelingt.
func (r *Router) chain(ctx context.Context, channel string, call func(*Step) error) error {
	steps := r.steps(channel)
	if len(steps) == 0 {
		return i18n.Errorf("Kein KI-Anbieter für den Channel „%s“", channel)
	}
	fail := &ChainError{}
	for _, s := range steps {
		if !r.open(s) {
			fail.Reasons, fail.Last = append(fail.Reasons, s.Name+": "+i18n.T("Monatslimit erreicht")), ErrLimit
			continue
		}
		err := call(s)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		fail.Reasons, fail.Last = append(fail.Reasons, s.Name+": "+err.Error()), err
	}
	if len(steps) == 1 && !errors.Is(fail.Last, ErrLimit) {
		return fail.Last
	}
	return fail
}

func (r *Router) Respond(ctx context.Context, req Request) (*Result, error) {
	channel, err := r.resolve(req.Prompt)
	if err != nil {
		return nil, err
	}
	var res *Result
	err = r.chain(ctx, channel, func(s *Step) error {
		q := req
		q.Model = s.Model
		if s.Effort != "" {
			q.ReasoningEffort = s.Effort
		}
		out, err := s.Client.Respond(ctx, q)
		if err != nil {
			return err
		}
		cost := s.costOf(out.ReportedCost, s.tokenCost(out.InputTokens, out.CachedTokens, out.OutputTokens)+float64(out.Searches)*s.PriceSearch)
		out.Cost, out.Provider, out.Model = cost, s.Name, s.Model
		r.record(ctx, s, Usage{Channel: channel, Prompt: req.Prompt, TokensIn: &out.InputTokens, TokensOut: &out.OutputTokens, Searches: out.Searches, Cost: cost})
		res = out
		return nil
	})
	return res, err
}

// TranscribeStep: Transkription über einen bestimmten Eintrag (die Reihenfolge samt Whisper führt die App);
// Kosten nach Minuten, nil bei unbekannter Länge.
func (r *Router) TranscribeStep(ctx context.Context, id, name string, audio []byte, mime, language, prompt string) (string, float64, *float64, error) {
	var s *Step
	for _, x := range r.steps(ChannelTranscribe) {
		if x.ID == id {
			s = x
		}
	}
	if s == nil {
		return "", -1, nil, i18n.Errorf("Eintrag der Transkription fehlt")
	}
	if !r.open(s) {
		return "", -1, nil, ErrLimit
	}
	text, seconds, reported, err := s.Client.Transcribe(ctx, s.Model, name, audio, mime, language, prompt)
	if err != nil {
		return "", -1, nil, err
	}
	if seconds < 0 {
		// Länge unbekannt: Kosten nur, wenn der Anbieter sie meldet, sonst offen.
		r.record(ctx, s, Usage{Channel: ChannelTranscribe, Prompt: ChannelTranscribe, Cost: reported})
		return text, seconds, reported, nil
	}
	cost := s.costOf(reported, seconds/60*s.PriceMinute)
	r.record(ctx, s, Usage{Channel: ChannelTranscribe, Prompt: ChannelTranscribe, Seconds: &seconds, Cost: cost})
	return text, seconds, cost, nil
}

// Image erzeugt ein Bild über den Channel des Prompts (id = Prompt-Kennung); Kosten nil = unbekannt.
func (r *Router) Image(ctx context.Context, id, prompt, size, quality string) ([]byte, *float64, error) {
	channel, err := r.resolve(id)
	if err != nil {
		return nil, nil, err
	}
	var data []byte
	var cost *float64
	err = r.chain(ctx, channel, func(s *Step) error {
		d, use, err := s.Client.Image(ctx, s.Model, prompt, size, quality)
		if err != nil {
			return err
		}
		// Mit Tokens und Token-Preisen genau (Text-Eingabe + Bild-Ausgabe), sonst Schätzwert je Bild.
		byPrice := s.PriceImage
		if use.OutputTokens > 0 && s.PriceOut > 0 {
			byPrice = s.tokenCost(use.InputTokens, use.CachedTokens, use.OutputTokens)
		}
		data, cost = d, s.costOf(use.ReportedCost, byPrice)
		r.record(ctx, s, Usage{Channel: channel, Prompt: id, Images: 1, Cost: cost})
		return nil
	})
	return data, cost, err
}

// withSearx gibt der KI SearXNG als eigenes Werkzeug (Responses-API); die Treffer zählen als Suchen.
func (c *Client) withSearx(r Request, found *hitList) Request {
	call := r.Call
	r.Functions = append(append([]Function{}, r.Functions...), searxFunction)
	r.MaxFunctionRounds = max(1, r.MaxFunctionRounds) + max(1, r.MaxToolCalls)
	r.Call = func(ctx context.Context, name, args string) string {
		if name == searchTool {
			out, hits := c.searxText(ctx, args)
			found.add(hits)
			return out
		}
		if call == nil {
			return "Unbekanntes Werkzeug."
		}
		return call(ctx, name, args)
	}
	return r
}

// searxText: Treffer als Text für die KI (Fehler als Text, damit sie ohne weitermachen kann).
func (c *Client) searxText(ctx context.Context, args string) (string, []searchHit) {
	hits, err := c.searx(ctx, args)
	if err != nil {
		return "Websuche fehlgeschlagen: " + err.Error(), nil
	}
	var b strings.Builder
	for _, h := range hits {
		b.WriteString(h.Title + "\n" + h.URL + "\n" + h.Content + "\n\n")
	}
	if b.Len() == 0 {
		return "Keine Treffer.", nil
	}
	return b.String(), hits
}

// hitList sammelt die Treffer von SearXNG; Quelle wird, was die Antwort nennt.
type hitList struct {
	mu    sync.Mutex
	order []string
	byURL map[string]Citation
}

func (l *hitList) add(hits []searchHit) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byURL == nil {
		l.byURL = map[string]Citation{}
	}
	for _, h := range hits {
		if _, ok := l.byURL[h.URL]; !ok {
			l.byURL[h.URL] = Citation{Title: h.Title, URL: h.URL}
			l.order = append(l.order, h.URL)
		}
	}
}

// cited ergänzt cits um die Treffer, deren Adresse im Text steht.
func (l *hitList) cited(text string, cits []Citation) []Citation {
	seen := map[string]bool{}
	for _, c := range cits {
		seen[c.URL] = true
	}
	for _, u := range l.order {
		if !seen[u] && strings.Contains(text, u) {
			seen[u] = true
			cits = append(cits, l.byURL[u])
		}
	}
	return cits
}
