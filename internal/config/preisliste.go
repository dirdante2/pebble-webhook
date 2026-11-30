package config

import (
	"sync/atomic"
	"time"
)

// Preisliste eines Anbieters (heute OpenAI): die App holt sie monatlich von der offiziellen Preisseite und legt sie
// in kv ab; sie überschreibt die Preise der festen Modellauswahl (ProviderType.ListPrices). Fehlt sie, gelten die
// Preise aus dem Code (Stand der Version).

// ListPrice: Preise eines Modells laut Liste (USD; Tokens je 1 Mio., Transkription je Minute). Bildmodelle: In = Text-
// Eingabe, Out = Bild-Ausgabe.
type ListPrice struct {
	In     float64 `json:"ein,omitempty"`
	Cached float64 `json:"cache,omitempty"`
	Out    float64 `json:"aus,omitempty"`
	Minute float64 `json:"minute,omitempty"`
}

// PriceList: abgerufene Preisliste.
type PriceList struct {
	Time   time.Time            `json:"zeit"`
	Source string               `json:"quelle"`
	Models map[string]ListPrice `json:"modelle"`
	Search float64              `json:"suche,omitempty"` // je Websuche-Aufruf
}

var priceList atomic.Pointer[PriceList]

// SetPriceList setzt die geltende Preisliste (nil = Preise aus dem Code).
func SetPriceList(p *PriceList) { priceList.Store(p) }

// CurrentPriceList: geltende Preisliste (nil = keine abgerufen).
func CurrentPriceList() *PriceList { return priceList.Load() }

// Price: Modell der festen Auswahl eines Channels mit den geltenden Preisen (Liste vor Code).
func (t *ProviderType) Price(channel, id string) (CatalogModel, bool) {
	m := t.CatalogModel(channel, id)
	if m == nil {
		return CatalogModel{}, false
	}
	out := *m
	if pl := CurrentPriceList(); t.ListPrices && pl != nil {
		applyListPrice(channel, &out, pl)
	}
	return out, true
}

func applyListPrice(channel string, m *CatalogModel, pl *PriceList) {
	p, ok := pl.Models[m.ID]
	if !ok {
		return
	}
	switch channel {
	case ChannelTranscribe:
		if p.Minute > 0 {
			m.PriceMinute = p.Minute
		}
	default:
		if p.In > 0 && p.Out > 0 {
			m.PriceIn, m.PriceCached, m.PriceOut = p.In, p.Cached, p.Out
		}
		if pl.Search > 0 && m.PriceSearch > 0 {
			m.PriceSearch = pl.Search
		}
	}
}

// ProviderTypesView: alle Anbieter-Arten mit den geltenden Preisen (für die Oberfläche).
func ProviderTypesView() []ProviderType {
	pl := CurrentPriceList()
	out := make([]ProviderType, len(ProviderTypes))
	copy(out, ProviderTypes)
	for i := range out {
		if !out[i].ListPrices || pl == nil {
			continue
		}
		models := map[string][]CatalogModel{}
		for ch, list := range out[i].Models {
			cp := append([]CatalogModel(nil), list...)
			for k := range cp {
				applyListPrice(ch, &cp[k], pl)
			}
			models[ch] = cp
		}
		out[i].Models = models
	}
	return out
}
