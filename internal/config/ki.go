package config

import (
	"encoding/json"
	"log"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"pebble-webhook/internal/i18n"
)

// Besondere Einträge der Transkription (kein Zugang): Whisper auf diesem Server und der Text der Pebble-App.
const (
	EntryWhisper = "whisper"
	EntryPebble  = "pebble"
)

// AIAccess: ein Zugang mit eindeutigem Namen; mehrere gleicher Art sind möglich.
type AIAccess struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"art"`
	URL  string `json:"adresse,omitempty"`
	Key  string `json:"schluessel,omitempty"`
}

// Type: die Art des Zugangs aus der Liste der Anbieter-Arten (nil = unbekannt).
func (a *AIAccess) Type() *ProviderType { return ProviderTypeByID(a.Kind) }

// Cloud: Zugang mit Preisen und Kostenlimit (lokale und Suchmaschinen kosten nichts).
func (a *AIAccess) Cloud() bool { t := a.Type(); return t != nil && t.Cloud }

// AIEntry: ein Eintrag der Reihenfolge eines Bereichs. Preise in USD (Tokens je 1 Mio.), Limit je Kalendermonat.
type AIEntry struct {
	ID          string   `json:"id"`
	Access      string   `json:"zugang"` // ID eines Zugangs, whisper oder pebble
	Model       string   `json:"modell,omitempty"`
	PriceIn     *float64 `json:"preis_ein,omitempty"`
	PriceOut    *float64 `json:"preis_aus,omitempty"`
	PriceMinute *float64 `json:"preis_minute,omitempty"`
	PriceSearch *float64 `json:"preis_suche,omitempty"`
	PriceImage  *float64 `json:"preis_bild,omitempty"`
	LimitMonth  float64  `json:"limit_monat,omitempty"` // 0 = ohne Limit
	Search      []string `json:"websuche,omitempty"`    // Webrecherche: „anbieter“ und/oder ID eines SearXNG-Zugangs
	Off         bool     `json:"inaktiv,omitempty"`     // in der Gruppe „Inaktiv“: bleibt gespeichert, wird nicht genutzt
	// Private: nur Anbieter ohne Datenspeicherung (OpenRouter: provider.zdr, data_collection deny).
	Private bool `json:"datenschutz,omitempty"`
	// Effort: Nachdenken des Modells – "" = Vorgabe, none = aus, low, medium, high.
	Effort string `json:"aufwand,omitempty"`
	// Template: gespeicherter Filter der Modellwahl (OpenRouter); wöchentlich geprüft, ein besser passendes Modell wird
	// vorgeschlagen (nie selbst gewechselt).
	Template *ModelTemplate `json:"vorlage,omitempty"`
	// Dismissed: verworfener Vorschlag (Modell-ID) – bleibt aus, bis ein anderes Modell vorgeschlagen wird.
	Dismissed string `json:"vorschlag_verworfen,omitempty"`
}

// ModelTemplate: Filter der Modellwahl – je Kennzahl mindestens n von 5 Punkten, Preisstufe höchstens n von 3 (0 = alle) –
// und Sortierung: "qualitaet" (erste Kennzahl des Bereichs), "preis" (günstigstes) oder eine Kennzahl; "" = nicht gewählt
// (wie qualitaet). Das oberste passende Modell der Sortierung ist der Vorschlag.
type ModelTemplate struct {
	Min      map[string]int `json:"filter,omitempty"`
	PriceMax int            `json:"preis_max,omitempty"`
	Sort     string         `json:"sortierung,omitempty"`
}

// Empty: kein Filter gesetzt.
func (t *ModelTemplate) Empty() bool {
	if t == nil {
		return true
	}
	for _, n := range t.Min {
		if n > 0 {
			return false
		}
	}
	return t.PriceMax <= 0 && t.Sort == ""
}

// Active: die genutzten Einträge eines Channels in ihrer Reihenfolge.
func (a *AI) Active(channel string) []AIEntry {
	var out []AIEntry
	for _, e := range a.Channels[channel] {
		if !e.Off {
			out = append(out, e)
		}
	}
	return out
}

// AI: Zugänge, Channels und die Prompt-Zuordnung (Einstellungen KI_ZUGAENGE, KI_CHANNELS und KI_PROMPT_CHANNELS,
// als JSON; KI_CHANNELS hieß bis 4.10 KI_BEREICHE mit den früheren Bereichen als Schlüssel).
type AI struct {
	Accesses []AIAccess           `json:"zugaenge"`
	Channels map[string][]AIEntry `json:"channels"`
	// Prompts: Abweichungen der Prompt-Zuordnung von der Vorgabe der Registry (Prompt-ID → Channel).
	Prompts map[string]string `json:"prompts,omitempty"`
}

// Access liefert den Zugang zu einer ID (nil = keiner).
func (a *AI) Access(id string) *AIAccess {
	for i := range a.Accesses {
		if a.Accesses[i].ID == id {
			return &a.Accesses[i]
		}
	}
	return nil
}

// UsesWhisper: die Transkription nutzt Whisper auf diesem Server.
func (a *AI) UsesWhisper() bool {
	return slices.ContainsFunc(a.Active(ChannelTranscribe), func(e AIEntry) bool { return e.Access == EntryWhisper })
}

// PebbleText: der Text der Pebble-App wird übernommen (erster Eintrag der Transkription).
func (a *AI) PebbleText() bool {
	t := a.Active(ChannelTranscribe)
	return len(t) > 0 && t[0].Access == EntryPebble
}

// OnlyPebble: es gibt nichts außer dem Text der Pebble-App (neu transkribieren geht dann nicht).
func (a *AI) OnlyPebble() bool {
	return !slices.ContainsFunc(a.Active(ChannelTranscribe), func(e AIEntry) bool { return e.Access != EntryPebble })
}

// HasWebSearch: mindestens ein Eintrag des Channels kann im Web suchen.
func (a *AI) HasWebSearch(channel string) bool {
	for _, e := range a.Active(channel) {
		if len(e.Search) > 0 {
			return true
		}
	}
	return false
}

var aiIDRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// metricRe: Schlüssel einer Kennzahl in der Vorlage der Modellwahl (intelligenz, token_je_s …).
var metricRe = regexp.MustCompile(`^[a-z_]{1,40}$`)

// parseAI liest KI_ZUGAENGE, KI_CHANNELS und KI_PROMPT_CHANNELS. Ohne KI_CHANNELS entstehen die Channels aus den
// früheren Bereichen (KI_BEREICHE, bis 4.10; die Einstellung bleibt unangetastet stehen), ohne beide aus den
// Einzel-Einstellungen bis 4.3. Gespeichert wird der neue Stand erst beim nächsten Speichern der KI-Seite.
func parseAI(str func(k, def string) string) (AI, []string) {
	accRaw, chanRaw, areaRaw := str("KI_ZUGAENGE", ""), str("KI_CHANNELS", ""), str("KI_BEREICHE", "")
	ai := AI{Channels: map[string][]AIEntry{}}
	if promptRaw := str("KI_PROMPT_CHANNELS", ""); promptRaw != "" {
		if err := json.Unmarshal([]byte(promptRaw), &ai.Prompts); err != nil {
			return ai, []string{i18n.T("KI-Prompt-Zuordnung nicht lesbar")}
		}
	}
	if accRaw == "" && chanRaw == "" && areaRaw == "" {
		d := deriveAI(str)
		d.Prompts = ai.Prompts
		return d, nil
	}
	if accRaw != "" {
		if err := json.Unmarshal([]byte(accRaw), &ai.Accesses); err != nil {
			return ai, []string{i18n.T("KI-Zugänge nicht lesbar")}
		}
	}
	switch {
	case chanRaw != "":
		if err := json.Unmarshal([]byte(chanRaw), &ai.Channels); err != nil {
			return ai, []string{i18n.T("KI-Channels nicht lesbar")}
		}
	case areaRaw != "":
		areas := map[string][]AIEntry{}
		if err := json.Unmarshal([]byte(areaRaw), &areas); err != nil {
			return ai, []string{i18n.T("KI-Bereiche nicht lesbar")}
		}
		ai.Channels = channelsFromAreas(areas)
	}
	return ai, nil
}

// channelsFromAreas bildet die früheren Bereiche (bis 4.10) auf die Channels ab. Eintrags-Kennungen bleiben
// unverändert (Monatslimits rechnen je Kennung weiter); nur „Aufwand hoch“ bekommt Kopien der Auswertung mit neuen
// Kennungen, damit der Channel sofort Einträge hat – verhaltensgleich, bis ein stärkeres Modell gewählt wird.
// Mail-Einträge, deren Zugang in „Aufwand niedrig“ noch fehlt, hängen inaktiv dort an (nichts geht verloren).
func channelsFromAreas(areas map[string][]AIEntry) map[string][]AIEntry {
	ch := map[string][]AIEntry{}
	for _, c := range []string{ChannelTranscribe, ChannelResearch, ChannelImage, ChannelDecision} {
		if list, ok := areas[c]; ok {
			ch[c] = list
		}
	}
	if list, ok := areas[legacyAreaTitle]; ok {
		ch[ChannelLow] = list
	}
	if list, ok := areas[legacyAreaDictation]; ok {
		ch[ChannelMid] = list
		for i, e := range list {
			e.ID = "aufwand-hoch-" + strconv.Itoa(i+1)
			ch[ChannelHigh] = append(ch[ChannelHigh], e)
		}
	}
	for _, e := range areas[legacyAreaMail] {
		used := slices.ContainsFunc(ch[ChannelLow], func(x AIEntry) bool { return x.Access == e.Access })
		if used {
			log.Printf("KI: Mail-Eintrag %s entfällt (Zugang steht schon in „Aufwand niedrig“)", e.ID)
			continue
		}
		e.Off = true
		ch[ChannelLow] = append(ch[ChannelLow], e)
		log.Printf("KI: Mail-Eintrag %s inaktiv nach „Aufwand niedrig“ übernommen – bei Bedarf dort aktivieren", e.ID)
	}
	return ch
}

// deriveAI: Zugänge und Channels aus den Einzel-Einstellungen bis 4.3 (OPENAI_API_KEY, TITLE_PROVIDER, …);
// baut erst die früheren Bereiche und bildet sie dann auf die Channels ab.
func deriveAI(str func(k, def string) string) AI {
	ai := AI{}
	areas := map[string][]AIEntry{}
	on := func(k, def string) bool { return str(k, def) == "aktiv" }
	if key := str("OPENAI_API_KEY", ""); key != "" && on("OPENAI_ENABLED", "aktiv") {
		ai.Accesses = append(ai.Accesses, AIAccess{ID: "openai", Name: "OpenAI", Kind: "openai", URL: strings.TrimRight(str("OPENAI_BASE_URL", "https://api.openai.com/v1"), "/"), Key: key})
	}
	if u := str("SERVICE_BASE_URL", ""); u != "" && on("SERVICE_ENABLED", "inaktiv") {
		ai.Accesses = append(ai.Accesses, AIAccess{ID: "dienst", Name: "Dienst", Kind: "dienst", URL: strings.TrimRight(u, "/"), Key: str("SERVICE_API_KEY", "")})
	}
	if u := str("LOCAL_BASE_URL", ""); u != "" && on("LOCAL_ENABLED", "inaktiv") {
		ai.Accesses = append(ai.Accesses, AIAccess{ID: "lokal", Name: "Lokal", Kind: "lokal", URL: strings.TrimRight(u, "/")})
	}
	if u := str("SEARXNG_URL", ""); u != "" && on("SEARXNG_ENABLED", "inaktiv") {
		ai.Accesses = append(ai.Accesses, AIAccess{ID: "searxng", Name: "SearXNG", Kind: "searxng", URL: strings.TrimRight(u, "/")})
	}
	price := func(k string) *float64 {
		f, err := strconv.ParseFloat(str(k, ""), 64)
		if err != nil || f < 0 {
			return nil
		}
		return &f
	}
	add := func(area, access string, e AIEntry) {
		a := ai.Access(access)
		if a == nil && access != EntryWhisper && access != EntryPebble {
			return
		}
		e.ID, e.Access = area+"-"+strconv.Itoa(len(areas[area])+1), access
		if a == nil || !a.Cloud() {
			e.PriceIn, e.PriceOut, e.PriceMinute, e.PriceSearch, e.PriceImage = nil, nil, nil, nil, nil
		}
		areas[area] = append(areas[area], e)
	}
	cloud := AIEntry{Model: str("OPENAI_TRANSCRIBE_MODEL", "gpt-4o-transcribe"), PriceMinute: price("PRICE_TRANSCRIBE_PER_MIN")}
	provider := str("TRANSCRIBE_PROVIDER", "openai")
	switch str("TRANSCRIPTION", "openai") {
	case "pebble":
		add(ChannelTranscribe, EntryPebble, AIEntry{})
		add(ChannelTranscribe, provider, cloud)
	case "lokal":
		add(ChannelTranscribe, EntryWhisper, AIEntry{})
	case "lokal-openai":
		add(ChannelTranscribe, EntryWhisper, AIEntry{})
		add(ChannelTranscribe, provider, cloud)
	default:
		add(ChannelTranscribe, provider, cloud)
	}
	add(legacyAreaTitle, str("TITLE_PROVIDER", "openai"), AIEntry{Model: str("OPENAI_TITLE_MODEL", ""), PriceIn: price("PRICE_TITLE_INPUT_PER_MTOK"), PriceOut: price("PRICE_TITLE_OUTPUT_PER_MTOK")})
	dictIn, dictOut := price("PRICE_DICTATION_INPUT_PER_MTOK"), price("PRICE_DICTATION_OUTPUT_PER_MTOK")
	if dictIn == nil && dictOut == nil {
		dictIn, dictOut = price("PRICE_PLAN_INPUT_PER_MTOK"), price("PRICE_PLAN_OUTPUT_PER_MTOK")
	}
	// Websuche wie früher für Webrecherche und Auswertung gemeinsam (RESEARCH_WEB_SEARCH).
	search := func(provider string) []string {
		var out []string
		for _, s := range strings.Split(str("RESEARCH_WEB_SEARCH", "anbieter"), ",") {
			switch {
			case s == "anbieter" && provider != "lokal":
				out = append(out, "anbieter")
			case s == "searxng" && ai.Access("searxng") != nil:
				out = append(out, "searxng")
			}
		}
		return out
	}
	withSearch := func(e AIEntry, provider string) AIEntry {
		e.Search = search(provider)
		if slices.Contains(e.Search, "anbieter") {
			e.PriceSearch = price("PRICE_SEARCH_PER_CALL")
		}
		return e
	}
	dictation := str("DICTATION_PROVIDER", "openai")
	add(legacyAreaDictation, dictation, withSearch(AIEntry{Model: str("OPENAI_DICTATION_MODEL", str("OPENAI_PLAN_MODEL", "")), PriceIn: dictIn, PriceOut: dictOut}, dictation))
	research := str("RESEARCH_PROVIDER", "openai")
	add(ChannelResearch, research, withSearch(AIEntry{Model: str("OPENAI_PLAN_MODEL", ""), PriceIn: price("PRICE_PLAN_INPUT_PER_MTOK"), PriceOut: price("PRICE_PLAN_OUTPUT_PER_MTOK")}, research))
	if on("IMAGES_GENERATE", "aktiv") {
		add(ChannelImage, "openai", AIEntry{Model: str("OPENAI_IMAGE_MODEL", "gpt-image-1-mini"), PriceImage: price("PRICE_IMAGE_PER_PICTURE")})
	}
	ai.Channels = channelsFromAreas(areas)
	return ai
}

// check prüft Zugänge, Channels und Prompt-Zuordnung: eindeutige Namen, passende Art je Channel, Preise bei Cloud-Anbietern.
func (a *AI) check() (errs []string) {
	ids, names := map[string]bool{}, map[string]bool{}
	for _, x := range a.Accesses {
		name := strings.TrimSpace(x.Name)
		switch {
		case !aiIDRe.MatchString(x.ID) || ids[x.ID] || x.ID == EntryWhisper || x.ID == EntryPebble:
			errs = append(errs, i18n.Tf("Zugang „%s“: ungültige oder doppelte Kennung", name))
		case name == "":
			errs = append(errs, i18n.T("Ein Zugang hat keinen Namen"))
		case names[strings.ToLower(name)]:
			errs = append(errs, i18n.Tf("Zugang „%s“: Name doppelt", name))
		case x.Type() == nil:
			errs = append(errs, i18n.Tf("Zugang „%s“: unbekannte Art", name))
		case x.URL == "":
			errs = append(errs, i18n.Tf("Zugang „%s“: Adresse fehlt", name))
		case x.Type().Key == KeyRequired && x.Key == "":
			errs = append(errs, i18n.Tf("Zugang „%s“: Schlüssel fehlt", name))
		}
		if x.URL != "" {
			if u, err := url.Parse(x.URL); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(x.URL, " \t\n<>\"'") {
				errs = append(errs, i18n.Tf("Zugang „%s“: keine gültige http(s)-Adresse", name))
			}
		}
		ids[x.ID], names[strings.ToLower(name)] = true, true
	}
	for id, c := range a.Prompts {
		p := PromptByID(id)
		switch {
		case p == nil:
			errs = append(errs, i18n.Tf("Prompt-Zuordnung: unbekannter Prompt „%s“", id))
		case !slices.Contains(p.AllowedChannels(), c):
			errs = append(errs, i18n.Tf("Prompt „%s“: Channel „%s“ ist für ihn nicht zulässig", i18n.T(p.Title), c))
		}
	}
	entryIDs := map[string]bool{}
	for area, list := range a.Channels {
		if !slices.Contains(AIChannels, area) {
			errs = append(errs, i18n.Tf("Unbekannter KI-Channel „%s“", area))
			continue
		}
		active, seen := 0, map[string]bool{}
		for i, e := range list {
			label := i18n.Tf("%s, Eintrag %d", i18n.T(channelLabel[area]), i+1)
			if !e.Off {
				active++
			}
			if seen[e.Access] {
				errs = append(errs, label+i18n.T(": Zugang steht doppelt in diesem Channel"))
			}
			seen[e.Access] = true
			if !aiIDRe.MatchString(e.ID) || entryIDs[e.ID] {
				errs = append(errs, label+i18n.T(": ungültige oder doppelte Kennung"))
			}
			entryIDs[e.ID] = true
			acc := a.Access(e.Access)
			kind := e.Access
			if acc != nil {
				kind = acc.Kind
			}
			fits := (acc == nil && area == ChannelTranscribe && (e.Access == EntryWhisper || e.Access == EntryPebble)) ||
				(acc != nil && acc.Type() != nil && slices.Contains(acc.Type().Channels, area))
			if !fits {
				errs = append(errs, label+i18n.T(": Zugang fehlt oder passt nicht zu diesem Channel"))
				continue
			}
			if kind == EntryPebble && !e.Off && active > 1 {
				errs = append(errs, label+i18n.T(": „Text der Pebble-App“ geht nur als erster Eintrag"))
			}
			if acc != nil && (e.Model == "" || !modelRe.MatchString(e.Model)) {
				errs = append(errs, label+i18n.T(": Modell fehlt oder ist ungültig"))
			}
			if t := e.Template; t != nil {
				bad := t.PriceMax < 0 || t.PriceMax > 3 || (t.Sort != "" && !metricRe.MatchString(t.Sort))
				for k, n := range t.Min {
					bad = bad || n < 0 || n > 5 || !metricRe.MatchString(k)
				}
				if bad {
					errs = append(errs, label+i18n.T(": Vorlage der Modellwahl ist ungültig"))
				}
			}
			if e.LimitMonth < 0 || math.IsNaN(e.LimitMonth) {
				errs = append(errs, label+i18n.T(": Limit ist keine Zahl ab 0"))
			}
			// Ohne Preise und ohne gemeldete Kosten bleibt der Verbrauch unbekannt – ein Limit würde nie greifen.
			if acc != nil && acc.Type() != nil && e.LimitMonth > 0 && acc.Type().PricesOptional && !acc.Type().ReportsCost && !entryHasPrices(area, e) {
				errs = append(errs, label+i18n.T(": Monatslimit braucht Preise (dieser Anbieter meldet keine Kosten)"))
			}
			for _, p := range []*float64{e.PriceIn, e.PriceOut, e.PriceMinute, e.PriceSearch, e.PriceImage} {
				if p != nil && (*p < 0 || math.IsNaN(*p) || *p > 1_000_000) {
					errs = append(errs, label+i18n.T(": Preis ist keine Zahl ab 0"))
					break
				}
			}
			// Preise nötig bei Cloud-Anbietern, außer sie sind freiwillig (Kosten meldet der Anbieter oder bleiben offen).
			cloud := acc != nil && acc.Cloud() && !acc.Type().PricesOptional && !acc.Type().FixedPrices()
			switch {
			case !cloud:
			case area == ChannelTranscribe && e.PriceMinute == nil:
				errs = append(errs, label+i18n.T(": Preis je Minute fehlt"))
			case area == ChannelImage && e.PriceImage == nil:
				errs = append(errs, label+i18n.T(": Preis je Bild fehlt"))
			case area != ChannelTranscribe && area != ChannelImage && (e.PriceIn == nil || e.PriceOut == nil):
				errs = append(errs, label+i18n.T(": Preise für Eingabe und Ausgabe fehlen"))
			}
			for _, s := range e.Search {
				switch {
				case !slices.Contains(textChannels, area):
					errs = append(errs, label+i18n.T(": Websuche gibt es nur bei Text-Channels"))
				case s == "anbieter" && (acc == nil || acc.Type() == nil || !acc.Type().Search):
					errs = append(errs, label+i18n.T(": ein lokales Modell sucht nicht selbst im Web – SearXNG wählen oder ohne Websuche"))
				case s == "anbieter" && e.PriceSearch == nil && cloud:
					errs = append(errs, label+i18n.T(": Preis je Websuche fehlt"))
				case s != "anbieter" && (a.Access(s) == nil || a.Access(s).Type() == nil || a.Access(s).Type().API != APISearxng):
					errs = append(errs, label+i18n.T(": Websuche über einen unbekannten SearXNG-Zugang"))
				}
			}
		}
	}
	return errs
}

// normalize: Lokale Einträge und Sondereinträge tragen keine Preise und kein Limit.
func (a *AI) normalize() {
	for i := range a.Accesses {
		x := &a.Accesses[i]
		x.Name = strings.TrimSpace(x.Name)
		x.URL = strings.TrimRight(strings.TrimSpace(x.URL), "/")
		t := x.Type()
		if t == nil {
			continue
		}
		if t.URL != "" && (x.URL == "" || t.FixedURL) {
			x.URL = t.URL
		}
		if t.Key == KeyNone {
			x.Key = ""
		}
	}
	for area, list := range a.Channels {
		for i := range list {
			e := &list[i]
			e.Model = strings.TrimSpace(e.Model)
			// OpenAI: nur Modelle der Auswahl; eines, das ein Update entfernt hat, wird durch die Vorgabe ersetzt.
			if acc := a.Access(e.Access); acc != nil && acc.Type() != nil && len(acc.Type().Models[area]) > 0 && !acc.Type().HasModel(area, e.Model) {
				def := acc.Type().Models[area][0]
				if e.Model != "" {
					log.Printf("KI: Modell %s (%s) nicht mehr in der Auswahl – ersetzt durch %s", e.Model, area, def.ID)
				}
				e.Model = def.ID
			}
			// Feste Preise (Preisliste des Anbieters): nichts je Eintrag speichern, der Router liest die Liste.
			if acc := a.Access(e.Access); acc != nil && acc.Type() != nil && acc.Type().FixedPrices() {
				e.PriceIn, e.PriceOut, e.PriceMinute, e.PriceSearch, e.PriceImage = nil, nil, nil, nil, nil
			}
			if acc := a.Access(e.Access); acc == nil || !acc.Cloud() {
				e.PriceIn, e.PriceOut, e.PriceMinute, e.PriceSearch, e.PriceImage, e.LimitMonth = nil, nil, nil, nil, nil, 0
			}
			if !slices.Contains(e.Search, "anbieter") {
				e.PriceSearch = nil
			}
			if !slices.Contains([]string{"none", "low", "medium", "high"}, e.Effort) || area == ChannelTranscribe || area == ChannelImage {
				e.Effort = ""
			}
		}
		a.Channels[area] = list
	}
}

// entryHasPrices: Eintrag trägt die Preise, die sein Channel zum Rechnen braucht.
func entryHasPrices(area string, e AIEntry) bool {
	switch area {
	case ChannelTranscribe:
		return e.PriceMinute != nil
	case ChannelImage:
		return e.PriceImage != nil
	}
	return e.PriceIn != nil && e.PriceOut != nil
}
