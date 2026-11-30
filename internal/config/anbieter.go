package config

import "slices"

// Anbieter-Arten: was ein Zugang kann und wie er angesprochen wird. Neue Anbieter (z. B. OpenRouter, Groq, Gemini,
// Ollama) kommen als weiterer Eintrag in ProviderTypes dazu – mit fester oder vorgeschlagener Adresse, Schlüsselpflicht,
// Channels, eigener Websuche und optional einer festen Modellauswahl samt Preisen. Oberfläche, Prüfung und Router
// lesen alles von hier.

// Schnittstellen.
const (
	APIResponses = "responses" // OpenAI Responses-API (Websuche, Bilder, Transkription)
	APIChat      = "chat"      // OpenAI-kompatible Chat-Completions (Transkription über /audio/transcriptions)
	APISearxng   = "searxng"   // Suchmaschine, kein Modell
)

// Schlüssel eines Zugangs.
const (
	KeyRequired = "pflicht"
	KeyOptional = "optional"
	KeyNone     = "kein"
)

// CatalogModel: ein Modell der festen Auswahl mit seinen Preisen (USD; Tokens je 1 Mio.). Bei Bildmodellen ist PriceIn
// der Preis der Text-Eingabe, PriceOut der der Bild-Ausgabe; PriceImage schätzt ein Bild, falls keine Tokens kommen.
type CatalogModel struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	PriceIn     float64 `json:"preis_ein,omitempty"`
	PriceCached float64 `json:"preis_cache,omitempty"` // Eingabe aus dem Cache; 0 = wie PriceIn
	PriceOut    float64 `json:"preis_aus,omitempty"`
	PriceMinute float64 `json:"preis_minute,omitempty"`
	PriceSearch float64 `json:"preis_suche,omitempty"`
	PriceImage  float64 `json:"preis_bild,omitempty"`
}

// ProviderType: eine Anbieter-Art.
type ProviderType struct {
	ID       string                    `json:"id"`
	Name     string                    `json:"name"`
	Text     string                    `json:"text"`              // kurz, was er ist
	API      string                    `json:"api"`               // APIResponses | APIChat | APISearxng
	URL      string                    `json:"adresse"`           // Vorgabe der Adresse (leer = einzutragen)
	FixedURL bool                      `json:"adresse_fest"`      // Adresse steht fest, nicht änderbar
	Key      string                    `json:"schluessel"`        // KeyRequired | KeyOptional | KeyNone
	Cloud    bool                      `json:"cloud"`             // kostet: Preise und Monatslimit je Eintrag
	Channels []string                  `json:"channels"`          // Channels, die er bedienen kann
	Search   bool                      `json:"suche"`             // eigene Websuche („Suche des Anbieters“)
	Plugin   bool                      `json:"-"`                 // Websuche als OpenRouter-Web-Plugin
	Models   map[string][]CatalogModel `json:"modelle,omitempty"` // feste Auswahl je Channel (erstes = Vorgabe); leer = frei
	// PricesOptional: Preise je Eintrag sind freiwillig; ohne sie gelten die Kosten, die der Anbieter selbst meldet,
	// sonst bleiben sie unbekannt.
	PricesOptional bool `json:"preise_optional,omitempty"`
	// ReportsCost: der Anbieter meldet die Kosten jeder Anfrage selbst (Monatslimit wirkt auch ohne Preise).
	ReportsCost bool `json:"meldet_kosten,omitempty"`
	// ListPrices: Preise kommen aus der monatlich abgerufenen Preisliste des Anbieters (siehe preisliste.go).
	ListPrices bool `json:"preisliste,omitempty"`
	// OAuth: Konto des Nutzers verbinden statt Schlüssel einfügen ("openrouter" = OAuth PKCE von OpenRouter).
	OAuth string `json:"oauth,omitempty"`
}

// FixedPrices: die Preise stehen in der Modellauswahl fest (laut Preisliste des Anbieters) und werden nicht je Eintrag
// eingetragen.
func (t *ProviderType) FixedPrices() bool { return t.Cloud && !t.PricesOptional && len(t.Models) > 0 }

// CatalogModel: Modell der festen Auswahl eines Channels (nil = nicht enthalten).
func (t *ProviderType) CatalogModel(channel, id string) *CatalogModel {
	for i, m := range t.Models[channel] {
		if m.ID == id {
			return &t.Models[channel][i]
		}
	}
	return nil
}

// HasModel: Modell steht in der festen Auswahl des Channels.
func (t *ProviderType) HasModel(channel, id string) bool {
	return slices.ContainsFunc(t.Models[channel], func(m CatalogModel) bool { return m.ID == id })
}

// ProviderTypes: alle Anbieter-Arten in der Reihenfolge der Auswahl. OpenAI-Preise: offizielle Preisliste
// (developers.openai.com/api/docs/pricing, Standard, kurzer Kontext), Stand 29.11.2026; Websuche 10 $ je 1000 Aufrufe.
// Fällt ein Modell weg, ersetzt normalize gespeicherte Einträge durch die Vorgabe.
var ProviderTypes = func() []ProviderType {
	luna := CatalogModel{ID: "gpt-6-luna", Name: "GPT-6 Luna (klein, schnell)", PriceIn: 0.10, PriceCached: 0.01, PriceOut: 0.50, PriceSearch: 0.01}
	terra := CatalogModel{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra (mittel)", PriceIn: 1, PriceCached: 0.05, PriceOut: 5, PriceSearch: 0.01}
	sol := CatalogModel{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol (groß, gründlich)", PriceIn: 2, PriceCached: 0.10, PriceOut: 10, PriceSearch: 0.01}
	sol61 := CatalogModel{ID: "gpt-6.1-sol", Name: "GPT-6.1 Sol (groß)", PriceIn: 2, PriceCached: 0.10, PriceOut: 10, PriceSearch: 0.01}
	astra := CatalogModel{ID: "gpt-6.2-astra", Name: "GPT-6.2 Astra (sehr groß, teuer)", PriceIn: 8, PriceCached: 0.40, PriceOut: 40, PriceSearch: 0.01}
	text := []CatalogModel{luna, terra, sol, sol61}
	big := []CatalogModel{sol, sol61, terra, luna, astra}
	high := []CatalogModel{sol, astra, sol61, terra}
	return []ProviderType{
		{ID: "openrouter", Name: "OpenRouter", Text: "Ein Konto für viele Modelle (Claude, Grok, Gemini, GPT u. a.), mit Websuche; verbinden mit deinem OpenRouter-Konto statt API-Schlüssel.",
			API: APIChat, URL: "https://openrouter.ai/api/v1", FixedURL: true, Key: KeyRequired, Cloud: true, Plugin: true, PricesOptional: true, ReportsCost: true, OAuth: "openrouter",
			Channels: []string{ChannelTranscribe, ChannelLow, ChannelMid, ChannelHigh, ChannelResearch, ChannelImage, ChannelDecision}, Search: true,
		},
		{ID: "openai", Name: "OpenAI", Text: "OpenAI mit eigener Websuche und Bildern.", API: APIResponses, URL: "https://api.openai.com/v1",
			Key: KeyRequired, Cloud: true, Channels: []string{ChannelTranscribe, ChannelLow, ChannelMid, ChannelHigh, ChannelResearch, ChannelImage}, Search: true,
			ListPrices: true, Models: map[string][]CatalogModel{
				ChannelTranscribe: {
					{ID: "gpt-transcribe", Name: "GPT Transcribe", PriceMinute: 0.0045},
					{ID: "gpt-4o-transcribe", Name: "GPT-4o Transcribe", PriceMinute: 0.006},
					{ID: "gpt-4o-mini-transcribe", Name: "GPT-4o mini Transcribe (günstig)", PriceMinute: 0.003},
					{ID: "whisper-1", Name: "Whisper", PriceMinute: 0.006},
				},
				ChannelLow: text, ChannelMid: big, ChannelHigh: high, ChannelResearch: big,
				ChannelImage: {
					{ID: "gpt-image-1-mini", Name: "GPT Image 1 mini (günstig)", PriceIn: 2, PriceCached: 0.20, PriceOut: 8, PriceImage: 0.005},
					{ID: "gpt-image-2.6-flare", Name: "GPT Image 2.6 Flare", PriceIn: 5, PriceCached: 1.25, PriceOut: 30, PriceImage: 0.015},
					{ID: "gpt-image-2.6-sunburst", Name: "GPT Image 2.6 Sunburst", PriceIn: 5, PriceCached: 1.25, PriceOut: 30, PriceImage: 0.015},
					{ID: "gpt-image-2", Name: "GPT Image 2", PriceIn: 5, PriceCached: 1.25, PriceOut: 30, PriceImage: 0.015},
					{ID: "gpt-image-1.5", Name: "GPT Image 1.5", PriceIn: 5, PriceCached: 1.25, PriceOut: 32, PriceImage: 0.016},
				},
			}},
		{ID: "xai", Name: "xAI Grok", Text: "Grok von xAI mit eigener Websuche, Bildern und Transkription (API-Schlüssel von console.x.ai).",
			API: APIResponses, URL: "https://api.x.ai/v1", FixedURL: true, Key: KeyRequired, Cloud: true, PricesOptional: true, ReportsCost: true,
			Channels: []string{ChannelTranscribe, ChannelLow, ChannelMid, ChannelHigh, ChannelResearch, ChannelImage}, Search: true,
			Models: map[string][]CatalogModel{
				ChannelTranscribe: {{ID: "grok-voice-transcribe-2.0", Name: "Grok Voice Transcribe 2.0"}},
				ChannelLow:        {{ID: "grok-4.3", Name: "Grok 4.3 (schnell)"}, {ID: "grok-4.7", Name: "Grok 4.7 (groß)"}},
				ChannelMid:        {{ID: "grok-4.3", Name: "Grok 4.3 (schnell)"}, {ID: "grok-4.7", Name: "Grok 4.7 (groß)"}},
				ChannelHigh:       {{ID: "grok-4.7", Name: "Grok 4.7 (groß)"}, {ID: "grok-4.3", Name: "Grok 4.3 (schnell)"}},
				ChannelResearch:   {{ID: "grok-4.7", Name: "Grok 4.7 (groß)"}, {ID: "grok-4.3", Name: "Grok 4.3 (schnell)"}},
				ChannelImage:      {{ID: "grok-imagine-image-2.0", Name: "Grok Imagine Image 2.0"}, {ID: "grok-imagine-image", Name: "Grok Imagine Image"}},
			}},
		{ID: "gemini", Name: "Google Gemini", Text: "Gemini von Google mit Bildern und Transkription (API-Schlüssel aus Google AI Studio); Websuche über SearXNG.",
			API: APIChat, URL: "https://generativelanguage.googleapis.com/v1beta/openai", FixedURL: true, Key: KeyRequired, Cloud: true, PricesOptional: true,
			Channels: []string{ChannelTranscribe, ChannelLow, ChannelMid, ChannelHigh, ChannelResearch, ChannelImage},
			Models: map[string][]CatalogModel{
				ChannelTranscribe: {{ID: "gemini-3.5-flash-lite", Name: "Gemini 3.5 Flash-Lite"}, {ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen"}},
				ChannelLow:        {{ID: "gemini-3.5-flash-lite", Name: "Gemini 3.5 Flash-Lite (schnell)"}, {ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen"}},
				ChannelMid:        {{ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen"}, {ID: "gemini-4-carbon", Name: "Gemini 4 Carbon (groß)"}, {ID: "gemini-3.5-flash-lite", Name: "Gemini 3.5 Flash-Lite (schnell)"}},
				ChannelHigh:       {{ID: "gemini-4-carbon", Name: "Gemini 4 Carbon (groß)"}, {ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen"}},
				ChannelResearch:   {{ID: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen"}, {ID: "gemini-4-carbon", Name: "Gemini 4 Carbon (groß)"}},
				ChannelImage:      {{ID: "gemini-3.1-flash-image", Name: "Gemini 3.1 Flash Image"}, {ID: "gemini-nano-banana-2.1", Name: "Nano Banana 2.1"}, {ID: "gemini-3-pro-image", Name: "Gemini 3 Pro Image"}},
			}},
		{ID: "muse", Name: "Meta Muse", Text: "Muse von Meta mit eigener Websuche und Bildern (API-Schlüssel von dev.meta.ai).",
			API: APIResponses, URL: "https://api.meta.ai/v1", FixedURL: true, Key: KeyRequired, Cloud: true, PricesOptional: true,
			Channels: []string{ChannelLow, ChannelMid, ChannelHigh, ChannelResearch, ChannelImage}, Search: true,
			Models: map[string][]CatalogModel{
				ChannelLow:      {{ID: "muse-spark-1.3", Name: "Muse Spark 1.3"}},
				ChannelMid:      {{ID: "muse-spark-1.3", Name: "Muse Spark 1.3"}},
				ChannelHigh:     {{ID: "muse-spark-1.3", Name: "Muse Spark 1.3"}},
				ChannelResearch: {{ID: "muse-spark-1.3", Name: "Muse Spark 1.3"}},
				ChannelImage:    {{ID: "muse-image-1.0", Name: "Muse Image 1.0"}},
			}},
		{ID: "dienst", Name: "Dienst (OpenAI-kompatibel)", Text: "Beliebiger OpenAI-kompatibler Dienst, z. B. OpenRouter, Groq, Gemini, Mistral, Perplexity.",
			API: APIChat, Key: KeyOptional, Cloud: true, Channels: append([]string{ChannelTranscribe}, textChannels...), Search: true},
		{ID: "lokal", Name: "Lokal (Ollama, LM Studio)", Text: "Eigenes Modell im Netz, ohne Kosten; sucht nicht selbst im Web.",
			API: APIChat, URL: "", Key: KeyNone, Channels: textChannels},
		{ID: "searxng", Name: "SearXNG (Websuche)", Text: "Eigene Suchmaschine für die Websuche, auch für lokale Modelle.",
			API: APISearxng, Key: KeyNone},
	}
}()

// ProviderTypeByID liefert die Art zu einer ID (nil = unbekannt).
func ProviderTypeByID(id string) *ProviderType {
	for i := range ProviderTypes {
		if ProviderTypes[i].ID == id {
			return &ProviderTypes[i]
		}
	}
	return nil
}
