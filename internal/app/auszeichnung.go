package app

import (
	"strings"

	"pebble-webhook/internal/store"
)

// itemMark: Auszeichnung eines Listenpunkts in der Oberfläche – Icon und Farbe vor dem Text statt eines Textpräfixes.
// Der gespeicherte Text bleibt unverändert (Joplin, MCP, Uhr sehen ihn wie bisher). Icon-Namen kennt der Client
// (PUNKT_ICONS), Farben sind fest: neutral | gut | warn | schlecht | akzent.
type itemMark struct {
	Icon, Color, Label string
	Rest               string // Text ohne das Präfix, das die Auszeichnung ersetzt
}

// itemMarkers: Anbieter der Auszeichnung, der erste Treffer gilt. Neuer Anwendungsfall = eine Funktion mehr.
var itemMarkers = []func(a *App, it *store.ListItem) *itemMark{shipmentMark}

func (a *App) itemMark(it *store.ListItem) *itemMark {
	for _, f := range itemMarkers {
		if m := f(a, it); m != nil {
			return m
		}
	}
	return nil
}

// Sendungsstand → Icon und Farbe; unbekannter Stand: keine Auszeichnung (Text wie bisher).
var shipMarks = map[string][2]string{
	store.ShipOrdered: {"wagen", "neutral"}, store.ShipLabel: {"paket", "neutral"}, store.ShipShipped: {"lkw", "akzent"},
	store.ShipDelayed: {"lkw", "warn"}, store.ShipOutForDel: {"lkw", "akzent"}, store.ShipAttempt: {"warnung", "warn"},
	store.ShipPickup: {"laden", "warn"}, store.ShipDelivered: {"paket", "gut"}, store.ShipReturn: {"warnung", "schlecht"},
	store.ShipCancelled: {"warnung", "neutral"}, store.ShipProblem: {"warnung", "schlecht"},
}

// shipmentMark: Punkte einer Sendung beginnen mit „<Stand>: “ (shipItemTexts) – das Präfix wird zum Badge.
func shipmentMark(a *App, it *store.ListItem) *itemMark {
	if it.ShipmentID == "" {
		return nil
	}
	m, ok := shipMarks[it.ShipStatus]
	if !ok {
		return nil
	}
	name := shipStatusName(a, it.ShipStatus)
	rest, ok := strings.CutPrefix(it.Text, name+": ")
	if !ok {
		return nil
	}
	return &itemMark{Icon: m[0], Color: m[1], Label: name, Rest: rest}
}
