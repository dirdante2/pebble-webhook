package config

import "slices"

// Prompt-Registry: jede KI-Aufrufstelle der App ist ein Prompt mit stabiler Kennung. Der Prompttext selbst steht
// im Feature-Code und ändert sich nicht je Anfrage; hier stehen nur Kennung, Titel, Einsatzort und der
// Vorgabe-Channel. Die Zuordnung Prompt → Channel ist je Prompt umstellbar (KI_PROMPT_CHANNELS, nur Abweichungen);
// feste Prompts (Fixed) sind an die API ihres Channels gebunden (Transkription, Bilder, Entscheidungsmodelle).
type Prompt struct {
	ID      string `json:"id"`      // stabil, nie ändern: Schlüssel in ai_requests und KI_PROMPT_CHANNELS
	Title   string `json:"titel"`   // kurzer Name (deutsch; Übersetzung über i18n.T beim Ausliefern)
	Text    string `json:"text"`    // wo er zum Einsatz kommt, ein Satz
	Channel string `json:"vorgabe"` // Vorgabe-Channel
	Fixed   bool   `json:"fest"`    // an die API des Channels gebunden, nicht umstellbar
}

// Prompts: alle Aufrufstellen in der Reihenfolge der Anzeige.
var Prompts = []Prompt{
	{ID: "transkription", Title: "Transkription", Text: "Wandelt jede Aufnahme in Text um (Whisper oder Cloud).", Channel: ChannelTranscribe, Fixed: true},
	{ID: "notiz_auswertung", Title: "Notiz auswerten", Text: "Wertet jedes Diktat aus: Titel, Punkte, Listen, Tags, Termine.", Channel: ChannelMid},
	{ID: "notiz_entscheidung", Title: "Notiz vorab entscheiden", Text: "Klärt vor der Auswertung Art und Ziel der Notiz über das Entscheidungsmodell.", Channel: ChannelDecision, Fixed: true},
	{ID: "mail_lesen", Title: "E-Mail lesen", Text: "Zieht die Eckdaten aus einer eingegangenen E-Mail.", Channel: ChannelLow},
	{ID: "mail_pruefung", Title: "E-Mail prüfen", Text: "Stuft eine E-Mail über das Entscheidungsmodell ein (Art, Gefahr).", Channel: ChannelDecision, Fixed: true},
	{ID: "mail_auswertung", Title: "Sendung erkennen", Text: "Erkennt Sendungen und Bestellungen in einer E-Mail.", Channel: ChannelMid},
	{ID: "sendung_zuordnen", Title: "Paket zuordnen", Text: "Ordnet eine gemeldete Lieferung einer bekannten Sendung zu.", Channel: ChannelMid},
	{ID: "sendung_details", Title: "Sendungsdetails", Text: "Ergänzt Eckdaten zu einer Sendung im Hintergrund.", Channel: ChannelMid},
	{ID: "sendung_anweisung", Title: "Anweisung zur Sendung", Text: "Übernimmt eine KI-Anweisung in Stand und Daten einer Sendung.", Channel: ChannelMid},
	{ID: "planung_entscheidung", Title: "Planung vorab entscheiden", Text: "Prüft über das Entscheidungsmodell, zu welcher offenen Planung eine Runde gehört.", Channel: ChannelDecision, Fixed: true},
	{ID: "planung_zuordnung", Title: "Planung zuordnen", Text: "Ordnet eine neue Runde der passenden offenen Planung zu.", Channel: ChannelLow},
	{ID: "planung_recherche", Title: "Planungs-Recherche", Text: "Recherchiert den Stand einer Planung im Web und fasst ihn zusammen.", Channel: ChannelResearch},
	{ID: "einsortieren_entscheidung", Title: "Einsortieren vorab entscheiden", Text: "Wählt über das Entscheidungsmodell die Liste beim Einsortieren einer Planung.", Channel: ChannelDecision, Fixed: true},
	{ID: "planung_einsortieren", Title: "Planung einsortieren", Text: "Sortiert eine geschlossene Planung in Gruppen und Listen ein.", Channel: ChannelMid},
	{ID: "beschreibungen", Title: "Beschreibungen", Text: "Schreibt kurze Beschreibungen für Gruppen und Listen.", Channel: ChannelLow},
	{ID: "nachtrag_entscheidung", Title: "Nachtrag vorab entscheiden", Text: "Wählt über das Entscheidungsmodell die Liste beim Nachtrag alter Notizen.", Channel: ChannelDecision, Fixed: true},
	{ID: "nachtrag_einsortieren", Title: "Notizen nachtragen", Text: "Sortiert alte Notizen nachträglich in Gruppen und Listen ein.", Channel: ChannelMid},
	{ID: "termin_nachtrag", Title: "Termin-Nachtrag", Text: "Liest Termine aus alten Notizen nach.", Channel: ChannelLow},
	{ID: "lernlauf", Title: "Lernlauf", Text: "Verdichtet wöchentlich das Gedächtnis über den Nutzer.", Channel: ChannelHigh},
	{ID: "beobachtungen", Title: "Beobachtungen auswerten", Text: "Wertet gesammelte Korrekturen und Beobachtungen fürs Gedächtnis aus.", Channel: ChannelMid},
	{ID: "artikel_kurzname", Title: "Artikelnamen kürzen", Text: "Kürzt lange Artikeltitel aus dem Webhook-Eingang (Sendungen).", Channel: ChannelLow},
	{ID: "agent_kurztitel", Title: "Agent: Kurztitel", Text: "Benennt eine Agent-Aktion mit einem kurzen Titel.", Channel: ChannelLow},
	{ID: "freigabe_erklaerung", Title: "Agent: Freigabe erklären", Text: "Erklärt eine angefragte Agent-Freigabe in einem Satz.", Channel: ChannelLow},
	{ID: "agent_pruefung", Title: "Agent: Nur-Lesen-Prüfung", Text: "Prüft über das Entscheidungsmodell, ob ein Agent-Aufruf nur liest.", Channel: ChannelDecision, Fixed: true},
	{ID: "agent_passt", Title: "Agent: Schritt passt", Text: "Prüft über das Entscheidungsmodell, ob ein Agent-Schritt zum Auftrag passt.", Channel: ChannelDecision, Fixed: true},
	{ID: "bild_erzeugen", Title: "Bild erzeugen", Text: "Erzeugt Bilder zu Notizen, Planungen und Sendungen.", Channel: ChannelImage, Fixed: true},
	{ID: "trailer_recherche", Title: "Trailer suchen", Text: "Sucht den Trailer zu Filmen und Serien im Web (ohne YouTube-Schlüssel).", Channel: ChannelResearch},
}

// PromptByID: der Prompt zu einer Kennung (nil = unbekannt).
func PromptByID(id string) *Prompt {
	for i := range Prompts {
		if Prompts[i].ID == id {
			return &Prompts[i]
		}
	}
	return nil
}

// AllowedChannels: Channels, auf die ein Prompt gelegt werden darf. Feste Prompts nur ihre Vorgabe (API-gebunden),
// Text-Prompts die vier Text-Channels.
func (p *Prompt) AllowedChannels() []string {
	if p.Fixed {
		return []string{p.Channel}
	}
	return textChannels
}

// PromptChannels: aufgelöste Zuordnung Prompt → Channel (Vorgabe plus gespeicherte Abweichungen). Unbekannte oder
// unzulässige Abweichungen werden hier nicht geprüft (das macht check beim Laden), nur ignoriert.
func PromptChannels(overrides map[string]string) map[string]string {
	out := make(map[string]string, len(Prompts))
	for _, p := range Prompts {
		out[p.ID] = p.Channel
		if c, ok := overrides[p.ID]; ok && slices.Contains(p.AllowedChannels(), c) {
			out[p.ID] = c
		}
	}
	return out
}

// LegacyPurposeTitle: Anzeigename für Protokollzeilen vor der Registry (Spalten area/purpose). Kennungen, die es
// heute noch gibt (lernlauf, beschreibungen …), löst die Registry selbst auf; hier stehen nur die abgelösten und
// mehrdeutigen Namen.
var LegacyPurposeTitle = map[string]string{
	"diktat": "Notiz auswerten", "zuordnung": "Planung zuordnen", "einsortieren": "Einsortieren", "termin": "Termin-Nachtrag",
	"trailer": "Trailer suchen", "planung": "Planungs-Recherche", "mail": "Sendung erkennen", "agent": "Agent-Prüfung",
	"kurztitel": "Agent: Kurztitel", "entscheidung": "Notiz vorab entscheiden",
}
