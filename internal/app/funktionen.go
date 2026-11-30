package app

import (
	"net/http"

	"pebble-webhook/internal/config"
)

// Zusatzfunktionen (Sendungen, Aktionen) schaltet der Admin für die ganze Installation (config.Features). Ein
// Wechsel startet den Dienst neu; die Schalter wirken also auf Routen, Worker, KI und MCP ohne Laufzeit-Abgleich.

// featureOn: Funktion laut Einstellungen eingeschaltet.
func featureOn(cfg *config.Config, key string) bool {
	switch key {
	case config.FeatureShipments:
		return !cfg.ShipmentsOff
	case config.FeatureActions:
		return !cfg.ActionsOff
	}
	return true
}

// featureView: Schalter für die Web-App (/api/zaehler), Kennung der Oberfläche → an.
func featureView(cfg *config.Config) map[string]bool {
	return map[string]bool{"sendungen": !cfg.ShipmentsOff, "aktionen": !cfg.ActionsOff}
}

// hiddenArts: Arten von Einträgen ausgeschalteter Funktionen – im Verlauf ausgeblendet.
func hiddenArts(cfg *config.Config) []string {
	var out []string
	if cfg.ShipmentsOff {
		out = append(out, "sendung")
	}
	if cfg.ActionsOff {
		out = append(out, "aktion")
	}
	return out
}

// feature: Route nur bei eingeschalteter Funktion; sonst 404, als gäbe es sie nicht.
func (s *System) feature(key string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !featureOn(s.Cfg, key) {
			writeErr(w, http.StatusNotFound, "funktion_aus", "Diese Funktion ist ausgeschaltet")
			return
		}
		h(w, r)
	}
}

// newInstallFeatures: eine neue Installation startet schlank – Zusatzfunktionen, die der Assistent nicht
// ausdrücklich eingeschaltet hat, bleiben aus (bestehende Installationen ohne Wert behalten die Vorgabe „an“).
func newInstallFeatures(merged, in map[string]string) {
	for _, k := range config.Features {
		if _, ok := in[k]; !ok {
			merged[k] = "inaktiv"
		}
	}
}
