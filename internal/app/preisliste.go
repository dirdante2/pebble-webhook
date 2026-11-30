package app

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pebble-webhook/internal/config"
	"pebble-webhook/internal/i18n"
	"pebble-webhook/internal/openai"
)

// Preisliste von OpenAI: die Preise der OpenAI-Modellauswahl stehen nicht je Eintrag, sondern kommen von der
// offiziellen Preisseite. Ablauf:
// 1. Start: gespeicherte Liste aus kv laden (fehlt sie, gelten die Preise aus dem Code).
// 2. Stündlich prüfen: OpenAI-Zugang vorhanden und Liste älter als 30 Tage (bzw. keine da) → Seite abrufen,
//    höchstens ein Versuch je Tag.
// 3. Seite auswerten (Tabellen der Seite als Astro-Props): Text Standard-Stufe (Eingabe, Cache, Ausgabe),
//    Bilder (Text-Eingabe, Bild-Ausgabe), Transkription (je Minute), Websuche (je 1000 Aufrufe).
// 4. Plausibel (alle Textmodelle der Auswahl gefunden) → in kv ablegen, Router mit den neuen Preisen tauschen,
//    Änderungen ins Log. Sonst alte Liste behalten.
// 5. „Prüfen“ am OpenAI-Zugang ruft sofort neu ab.

const (
	priceListKey      = "openai-preisliste"
	priceListTryKey   = "openai-preisliste-versuch"
	priceListURL      = "https://developers.openai.com/api/docs/pricing"
	priceListInterval = 30 * 24 * time.Hour
	priceListBackoff  = 24 * time.Hour
)

// loadPriceList setzt die gespeicherte Preisliste (beim Start).
func (s *System) loadPriceList() {
	raw, _ := s.DB.Get(priceListKey)
	if raw == "" {
		return
	}
	var pl config.PriceList
	if err := json.Unmarshal([]byte(raw), &pl); err != nil || len(pl.Models) == 0 {
		logf("KI: gespeicherte OpenAI-Preisliste nicht lesbar – Preise aus dem Code")
		return
	}
	config.SetPriceList(&pl)
	if r, ok := s.AI.(*openai.Router); ok {
		r.Replace(NewAI(s.KI().AI, s.DB))
	}
}

func (s *System) hasOpenAI() bool {
	return slices.ContainsFunc(s.KI().AI.Accesses, func(a config.AIAccess) bool { return a.Kind == "openai" })
}

// PriceListSchedule: monatlicher Abruf der OpenAI-Preisliste (stündlich geprüft).
func (s *System) PriceListSchedule(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.priceListTick(ctx, time.Now(), false)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// priceListTick ruft ab, wenn fällig (force: sofort, z. B. „Prüfen“ am Zugang).
func (s *System) priceListTick(ctx context.Context, now time.Time, force bool) {
	if !s.hasOpenAI() {
		return
	}
	if !force {
		if pl := config.CurrentPriceList(); pl != nil && now.Sub(pl.Time) < priceListInterval {
			return
		}
		if last, _ := s.DB.Get(priceListTryKey); last != "" {
			if t, err := time.Parse(time.RFC3339, last); err == nil && now.Sub(t) < priceListBackoff {
				return
			}
		}
	}
	s.DB.Set(priceListTryKey, now.UTC().Format(time.RFC3339))
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	pl, err := fetchPriceList(ctx, priceListURL)
	if err != nil {
		logf("KI: OpenAI-Preisliste nicht abrufbar: %v", err)
		return
	}
	pl.Time = now.UTC()
	logPriceChanges(config.CurrentPriceList(), pl)
	raw, _ := json.Marshal(pl)
	if err := s.DB.Set(priceListKey, string(raw)); err != nil {
		logf("KI: OpenAI-Preisliste nicht gespeichert: %v", err)
	}
	config.SetPriceList(pl)
	if r, ok := s.AI.(*openai.Router); ok {
		r.Replace(NewAI(s.KI().AI, s.DB))
	}
	logf("KI: OpenAI-Preisliste abgerufen (%d Modelle)", len(pl.Models))
}

// logPriceChanges: geänderte Preise der Modellauswahl ins Log.
func logPriceChanges(old, n *config.PriceList) {
	if old == nil {
		return
	}
	for id, p := range n.Models {
		if o, ok := old.Models[id]; ok && o != p {
			logf("KI: Preis %s geändert: %+v → %+v", id, o, p)
		}
	}
}

// priceListView: Stand der Preisliste für die Oberfläche (nil = Preise aus dem Code).
func priceListView() map[string]any {
	pl := config.CurrentPriceList()
	if pl == nil {
		return nil
	}
	return map[string]any{"zeit": pl.Time, "quelle": pl.Source}
}

var islandRe = regexp.MustCompile(`<astro-island[^>]*component-url="[^"]*pricing[^"]*"[^>]*\sprops="([^"]*)"`)

// fetchPriceList: Preisseite abrufen und auswerten.
func fetchPriceList(ctx context.Context, url string) (*config.PriceList, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; pebble-webhook)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	pl, err := parsePriceList(string(body))
	if err != nil {
		return nil, err
	}
	pl.Source = url
	return pl, nil
}

// parsePriceList wertet die Tabellen der Preisseite aus und prüft, ob alle Textmodelle der Auswahl dabei sind.
func parsePriceList(page string) (*config.PriceList, error) {
	pl := &config.PriceList{Models: map[string]config.ListPrice{}}
	for _, m := range islandRe.FindAllStringSubmatch(page, -1) {
		var raw map[string]any
		if json.Unmarshal([]byte(html.UnescapeString(m[1])), &raw) != nil {
			continue
		}
		props, _ := devalue(raw).(map[string]any)
		if props == nil {
			continue
		}
		if tier, ok := props["tier"].(string); ok {
			if tier != "standard" {
				continue
			}
			// Text, Standard: Modell, Eingabe, Cache, [Cache-Schreiben], Ausgabe.
			for _, r := range list(props["rows"]) {
				row := list(r)
				if len(row) < 4 {
					continue
				}
				id := cellName(row[0])
				in, cached, out := num(row[1]), num(row[2]), num(row[len(row)-1])
				if id != "" && in > 0 && out > 0 {
					if _, seen := pl.Models[id]; !seen {
						pl.Models[id] = config.ListPrice{In: in, Cached: cached, Out: out}
					}
				}
			}
			continue
		}
		for _, g := range list(props["groups"]) {
			grp, _ := g.(map[string]any)
			id := cellName(grp["model"])
			rows := list(grp["rows"])
			switch {
			case id == "Web search" && len(rows) > 0:
				if v := perCall(rowText(list(rows[0]))); v > 0 && pl.Search == 0 {
					pl.Search = v
				}
			case strings.Contains(id, "image"):
				// Bilder (erste Tabelle = Standard): Zeile Image (Eingabe, Ausgabe, Cache), Zeile Text (Eingabe, Ausgabe, Cache).
				if _, seen := pl.Models[id]; seen {
					continue
				}
				var p config.ListPrice
				for _, r := range rows {
					row := list(r)
					if len(row) < 4 {
						continue
					}
					switch cellName(row[0]) {
					case "Image":
						p.Out = num(row[2])
					case "Text":
						p.In, p.Cached = num(row[1]), num(row[3])
					}
				}
				if p.In > 0 && p.Out > 0 {
					pl.Models[id] = p
				}
			case len(rows) > 0:
				// Transkription: Einsatz, Eingabe, Ausgabe, „$0.006 / minute“.
				row := list(rows[0])
				if len(row) < 2 {
					continue
				}
				if v := perMinute(cellName(row[len(row)-1])); v > 0 {
					if strings.EqualFold(id, "whisper") {
						id = "whisper-1"
					}
					if _, seen := pl.Models[id]; !seen {
						pl.Models[id] = config.ListPrice{Minute: v}
					}
				}
			}
		}
	}
	// Plausibel nur, wenn jedes Textmodell der OpenAI-Auswahl in der Liste steht (sonst hat sich die Seite geändert).
	var missing []string
	if t := config.ProviderTypeByID("openai"); t != nil {
		for _, m := range t.Models[config.ChannelLow] {
			if _, ok := pl.Models[m.ID]; !ok {
				missing = append(missing, m.ID)
			}
		}
	}
	if len(missing) > 0 {
		return nil, i18n.Errorf("Preisseite unvollständig, fehlt: %s", strings.Join(missing, ", "))
	}
	return pl, nil
}

// devalue löst die Astro-Kodierung auf: [0, Wert] (Objekte darin Feld für Feld) und [1, [Elemente]].
func devalue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = devalue(e)
		}
		return out
	case []any:
		if len(x) == 2 {
			if t, ok := x[0].(float64); ok {
				switch t {
				case 0:
					if m, ok := x[1].(map[string]any); ok {
						return devalue(m)
					}
					return x[1]
				case 1:
					arr, _ := x[1].([]any)
					out := make([]any, len(arr))
					for i, e := range arr {
						out[i] = devalue(e)
					}
					return out
				}
			}
		}
		if len(x) == 1 { // [0] ohne Wert
			return nil
		}
	}
	return v
}

func list(v any) []any { a, _ := v.([]any); return a }

// cellName: Text einer Zelle (auch {"label": …} oder {"__pricingHtml": …}).
func cellName(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		for _, k := range []string{"label", "__pricingHtml"} {
			if s, ok := x[k].(string); ok {
				return s
			}
		}
	}
	return ""
}

func rowText(row []any) string {
	var b strings.Builder
	for _, c := range row {
		b.WriteString(cellName(c))
		b.WriteString(" ")
	}
	return b.String()
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(x), "$"), 64)
		return f
	}
	return 0
}

var (
	perMinuteRe = regexp.MustCompile(`\$([0-9.]+)\s*/\s*minute`)
	perCallRe   = regexp.MustCompile(`\$([0-9.]+)\s*/\s*1k calls`)
)

func perMinute(s string) float64 {
	if m := perMinuteRe.FindStringSubmatch(s); m != nil {
		f, _ := strconv.ParseFloat(m[1], 64)
		return f
	}
	return 0
}

func perCall(s string) float64 {
	if m := perCallRe.FindStringSubmatch(s); m != nil {
		f, _ := strconv.ParseFloat(m[1], 64)
		return f / 1000
	}
	return 0
}
