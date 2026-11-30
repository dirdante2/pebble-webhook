package config

// Channels der KI: allgemeine Fähigkeitsstufen statt fester Aufgaben. Jeder Channel hat eine Reihenfolge von
// Einträgen (Zugang + Modell): der erste nutzbare erledigt den Aufruf; scheitert er oder ist sein Monatslimit
// erreicht, übernimmt der nächste. Welcher Prompt welchen Channel nimmt, steht in der Prompt-Registry (prompts.go)
// und ist je Prompt umstellbar (Einstellung KI_PROMPT_CHANNELS).
const (
	ChannelTranscribe = "transkription"   // Audio zu Text
	ChannelLow        = "aufwand-niedrig" // einfache Textaufgaben: ein kleines Modell reicht
	ChannelMid        = "aufwand-mittel"  // normale Auswertungen
	ChannelHigh       = "aufwand-hoch"    // anspruchsvolle Aufgaben: das fähigste Modell
	ChannelResearch   = "recherche"       // Aufgaben mit Websuche
	ChannelDecision   = "entscheidung"    // Entscheidungsmodelle (OpenRouter Decisions-API)
	ChannelImage      = "bilder"          // Bilder erzeugen
)

// AIChannels: alle Channels in der Reihenfolge der Oberfläche.
var AIChannels = []string{ChannelTranscribe, ChannelLow, ChannelMid, ChannelHigh, ChannelResearch, ChannelDecision, ChannelImage}

// textChannels: Channels, zwischen denen Text-Prompts umgestellt werden können.
var textChannels = []string{ChannelLow, ChannelMid, ChannelHigh, ChannelResearch}

// channelLabel: Name eines Channels in Meldungen und Oberfläche.
var channelLabel = map[string]string{ChannelTranscribe: "Transkription", ChannelLow: "Aufwand niedrig", ChannelMid: "Aufwand mittel",
	ChannelHigh: "Aufwand hoch", ChannelResearch: "Webrecherche", ChannelDecision: "Entscheidung", ChannelImage: "Bilder"}

// ChannelLabel: Name eines Channels (roh, deutsch; Übersetzung über i18n.T beim Ausliefern).
func ChannelLabel(c string) string {
	if l, ok := channelLabel[c]; ok {
		return l
	}
	return c
}

// Frühere Bereiche (bis 4.10): Abbildung auf die Channels, für die Migration und für Altzeilen im Protokoll.
const (
	legacyAreaTitle     = "kurztitel"
	legacyAreaDictation = "auswertung"
	legacyAreaMail      = "mail"
)

// LegacyAreaChannel: Channel, unter dem Zeilen eines früheren Bereichs in Auswertungen erscheinen.
var LegacyAreaChannel = map[string]string{ChannelTranscribe: ChannelTranscribe, legacyAreaTitle: ChannelLow, legacyAreaMail: ChannelLow,
	legacyAreaDictation: ChannelMid, ChannelResearch: ChannelResearch, ChannelImage: ChannelImage, ChannelDecision: ChannelDecision}
