package app

import (
	"sort"
	"strings"
	"time"

	"pebble-webhook/internal/config"
	"pebble-webhook/internal/store"
)

// KI-Nutzung in der Statistik (Schalter TELEMETRY_AI, nur bei eingeschalteter Statistik): jeder Statistik-Bericht trägt
// sie mit (Feld ki) – drei Zeitfenster – letzter Tag, letzte 7 und 30 Tage – je Anbieter-Art, Modell und Channel:
// Zahl der Anfragen und Tokens aus dem Anfrage-Protokoll. Kein Datum, keine Kosten, keine Prompts, keine
// Zugangsnamen, kein Anbieter – nur Modell und Channel.

const telemetryMaxAIRows = 300

type telemetryAIRow struct {
	Model     string `json:"modell"`
	Channel   string `json:"channel"`
	Requests  int64  `json:"anfragen"`
	TokensIn  int64  `json:"tokens_ein"`
	TokensOut int64  `json:"tokens_aus"`
}

type telemetryAI struct {
	Windows map[string][]telemetryAIRow `json:"fenster"` // tag, woche, monat
}

// telemetryAIOn: KI-Nutzung mitsenden (Admin-Einstellung, Vorgabe an).
func (s *System) telemetryAIOn() bool {
	v, err := s.DB.Settings()
	if err != nil {
		return false
	}
	return v[config.TelemetryAI] != "inaktiv"
}

// telemetryAIUsage: KI-Nutzung zu now – je Fenster (1, 7, 30 Tage zurück) die Summen.
func (s *System) telemetryAIUsage(now time.Time) (*telemetryAI, error) {
	rows, err := s.DB.AIRequestsSince(0, now.AddDate(0, 0, -30).UnixMilli())
	if err != nil {
		return nil, err
	}
	windows := []struct {
		name string
		from int64
	}{{"tag", now.AddDate(0, 0, -1).UnixMilli()}, {"woche", now.AddDate(0, 0, -7).UnixMilli()}, {"monat", now.AddDate(0, 0, -30).UnixMilli()}}
	type key struct{ model, channel string }
	sums := map[string]map[key]*telemetryAIRow{}
	var app App
	for _, u := range rows {
		if u.Legacy && u.Prompt == store.AIPurposeCarry {
			continue
		}
		k := key{u.Model, app.requestChannel(u)}
		if k.model == "" {
			k.model = "unbekannt"
		}
		if k.channel == "" || !modelOK(k.model) {
			continue
		}
		for _, w := range windows {
			if u.At < w.from {
				continue
			}
			m := sums[w.name]
			if m == nil {
				m = map[key]*telemetryAIRow{}
				sums[w.name] = m
			}
			r := m[k]
			if r == nil {
				r = &telemetryAIRow{Model: k.model, Channel: k.channel}
				m[k] = r
			}
			r.Requests++
			if u.TokensIn != nil {
				r.TokensIn += int64(*u.TokensIn)
			}
			if u.TokensOut != nil {
				r.TokensOut += int64(*u.TokensOut)
			}
		}
	}
	out := &telemetryAI{Windows: map[string][]telemetryAIRow{}}
	for _, w := range windows {
		list := []telemetryAIRow{}
		for _, r := range sums[w.name] {
			list = append(list, *r)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Requests != list[j].Requests {
				return list[i].Requests > list[j].Requests
			}
			return list[i].Model < list[j].Model
		})
		if len(list) > telemetryMaxAIRows {
			list = list[:telemetryMaxAIRows]
		}
		out.Windows[w.name] = list
	}
	return out, nil
}

// modelOK: Modellname, wie ihn der Empfänger annimmt (sonst bleibt die Zeile weg, statt den Bericht zu verlieren).
func modelOK(m string) bool {
	if m == "" || len(m) > 120 {
		return false
	}
	for _, c := range m {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == ':' || c == '/' || c == '@' || c == '+' || c == '-') {
			return false
		}
	}
	return true
}

// ownAIAverages: eigene Tokens je Anfrage je Fenster, Channel und Modell (Name ohne Anbieter, wie beim Empfänger).
func ownAIAverages(u *telemetryAI) map[string][]map[string]any {
	out := map[string][]map[string]any{}
	for w, rows := range u.Windows {
		type sum struct{ req, in, out int64 }
		sums, order := map[[2]string]*sum{}, [][2]string{}
		for _, r := range rows {
			k := [2]string{r.Channel, r.Model[strings.LastIndexByte(r.Model, '/')+1:]}
			if sums[k] == nil {
				sums[k] = &sum{}
				order = append(order, k)
			}
			x := sums[k]
			x.req, x.in, x.out = x.req+r.Requests, x.in+r.TokensIn, x.out+r.TokensOut
		}
		list := []map[string]any{}
		for _, k := range order {
			x := sums[k]
			if x.req > 0 {
				list = append(list, map[string]any{"channel": k[0], "modell": k[1],
					"schnitt_ein": float64(x.in) / float64(x.req), "schnitt_aus": float64(x.out) / float64(x.req)})
			}
		}
		out[w] = list
	}
	return out
}
