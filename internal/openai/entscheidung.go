package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"pebble-webhook/internal/i18n"
)

// Entscheidungen über die Decisions-API von OpenRouter (POST /api/alpha/decisions): statt Text liefert das Modell zu
// einem Zustand (state) je Frage eine typisierte Antwort mit Wahrscheinlichkeiten. Ablauf:
// 1. Aufrufer stellt Fragen (choice: Kriterien je Antwort; noul: ja/nein) zum Text der Notiz.
// 2. Router nimmt den ersten Eintrag des Bereichs Entscheidung, scheitert er, den nächsten.
// 3. Antworten mit choice und confidence; refusal oder fehlende Antwort = nicht beantwortet.

// DecisionQuestion: eine Frage. Criteria: choice = Antwort → Beschreibung; noul = {"true": …, "false": …}.
type DecisionQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria,omitempty"`
}

// DecisionAnswer: Antwort auf eine Frage (Type "refusal" = abgelehnt).
type DecisionAnswer struct {
	Type          string             `json:"type"`
	Choice        string             `json:"choice,omitempty"`
	Noul          float64            `json:"noul,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Confidence    float64            `json:"confidence"`
}

// Decide stellt die Fragen zum Zustand (nur OpenRouter).
func (c *Client) Decide(ctx context.Context, model, state string, questions map[string]DecisionQuestion) (map[string]DecisionAnswer, int, *float64, error) {
	if c.Dialect != "openrouter" || !strings.HasSuffix(c.Base, "/v1") {
		return nil, 0, nil, i18n.Errorf("%s kann keine Entscheidungsmodelle", c.label())
	}
	data, _ := json.Marshal(map[string]any{"model": model, "state": state, "questions": questions})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(c.Base, "/v1")+"/alpha/decisions", bytes.NewReader(data))
	if err != nil {
		return nil, 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		Answers map[string]DecisionAnswer `json:"answers"`
		Usage   json.RawMessage           `json:"usage"`
	}
	if err := c.send(req, &out); err != nil {
		return nil, 0, nil, err
	}
	var u struct {
		In int `json:"input_tokens"`
	}
	json.Unmarshal(out.Usage, &u)
	return out.Answers, u.In, reportedCost(out.Usage), nil
}

// Decide: Entscheidung über den Channel des Prompts (id = Prompt-Kennung); Kosten meldet der Anbieter
// (nil = unbekannt). Die Antworten stehen kompakt im Protokoll (answerJSON).
func (r *Router) Decide(ctx context.Context, id, state string, questions map[string]DecisionQuestion) (map[string]DecisionAnswer, *float64, error) {
	channel, err := r.resolve(id)
	if err != nil {
		return nil, nil, err
	}
	var answers map[string]DecisionAnswer
	var cost *float64
	err = r.chain(ctx, channel, func(s *Step) error {
		a, in, reported, err := s.Client.Decide(ctx, s.Model, state, questions)
		if err != nil {
			return err
		}
		answers, cost = a, s.costOf(reported, float64(in)*s.PriceIn/1e6)
		r.record(ctx, s, Usage{Channel: channel, Prompt: id, TokensIn: &in, Cost: cost, Answer: answerJSON(a)})
		return nil
	})
	return answers, cost, err
}

// answerJSON: die Antworten kompakt fürs Protokoll – je Frage nur Wahl und Sicherheit (keine Kriterientexte,
// keine Inhalte der Notiz; system.db liegt unverschlüsselt).
func answerJSON(answers map[string]DecisionAnswer) string {
	out := map[string]map[string]any{}
	for q, a := range answers {
		switch a.Type {
		case "refusal":
			out[q] = map[string]any{"abgelehnt": true}
		case "noul":
			out[q] = map[string]any{"ja": round3(a.Noul)}
		default:
			out[q] = map[string]any{"wahl": a.Choice, "sicher": round3(a.Confidence)}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return ""
	}
	return string(b)
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
