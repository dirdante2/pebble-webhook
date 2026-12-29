package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"pebble-webhook/internal/i18n"
	"pebble-webhook/internal/store"
)

// MCP-Werkzeuge über die Listen hinaus: Termine, Suche in allen Notizen, Notiz per Nummer lesen.

var mcpToolsNotes = []map[string]any{
	{
		"name":        "termine",
		"description": "Termine aus den Sprachnotizen mit Datum, Uhrzeit, Ort und Nummer (#N). Vorgabe: alle offenen ab heute und verpasste unbestätigte. Für Fragen wie „Was steht an?“, „Termine diese Woche?“. Die Antwort beginnt mit dem heutigen Datum.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"tage":       map[string]any{"type": "integer", "description": "Nur Termine der nächsten N Tage (Vorgabe: alle kommenden)"},
			"vergangene": map[string]any{"type": "integer", "description": "Zusätzlich vergangene Termine der letzten N Tage, auch bestätigte"},
		}},
	},
	{
		"name":        "sendungen",
		"description": "Bestellungen und Pakete aus dem Mail-Eingang mit letztem Stand (bestellt, versendet, in Zustellung, abholbereit, zugestellt, Problem), Paketdienst und Sendungsnummer. Vorgabe: nur offene. Für Fragen wie „Wo ist mein Paket?“, „Was ist unterwegs?“.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"erledigte": map[string]any{"type": "boolean", "description": "Auch die zuletzt erledigten (höchstens 20)"},
		}},
	},
	{
		"name":        "sendungen_melden",
		"description": "Bestellungen und Pakete anlegen oder ihren Stand aktualisieren – z. B. nachdem du ein Postfach gelesen hast (Bestell-, Versand-, Zustell-, Abhol- oder Verspätungsmail). Je Paket ein Eintrag. Zuordnung: id (aus sendungen) > Sendungsnummer > Bestellnummer; sonst neue Sendung. Ein älterer Stand überschreibt keinen neueren. Erledigt setzt nur der Nutzer. Ist die Zuordnung nicht eindeutig, nennt die Antwort die Kandidaten: dann mit id oder neu=true erneut melden. Zugestellt, abholbereit, Problem und spätere Zustellung erzeugen eine Push-Benachrichtigung. Preise je Artikel in artikel[].preis, alle übrigen Angaben und Links in details mitgeben. Optional Produktfotos aus der Mail in bilder, damit man in der Notiz sieht, was bestellt wurde.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"pakete"}, "properties": map[string]any{
			"pakete": map[string]any{"type": "array", "description": "Höchstens 50 Pakete", "items": map[string]any{"type": "object", "required": []string{"status"}, "properties": map[string]any{
				"id":             map[string]any{"type": "string", "description": "Kennung einer bestehenden Sendung (aus sendungen), wenn bekannt"},
				"neu":            map[string]any{"type": "boolean", "description": "true = sicher ein weiteres Paket (Teillieferung), nicht zuordnen"},
				"haendler":       map[string]any{"type": "string", "description": "Shop oder Marktplatz, z. B. Amazon, Alibaba (nicht der einzelne Verkäufer)"},
				"bestellnummer":  map[string]any{"type": "string"},
				"paketdienst":    map[string]any{"type": "string", "description": "DHL, Deutsche Post, Hermes, DPD, GLS, UPS, FedEx, Amazon …"},
				"sendungsnummer": map[string]any{"type": "string"},
				"artikel": map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []string{"name"}, "properties": map[string]any{
					"name": map[string]any{"type": "string"}, "menge": map[string]any{"type": "integer"},
					"preis":    map[string]any{"type": "number", "description": "Einzelpreis in der Währung der Bestellung, z. B. 12.99 (nie umrechnen)"},
					"waehrung": map[string]any{"type": "string", "description": "Währung des Preises als ISO-Kürzel, z. B. USD; Vorgabe EUR"}}}},
				"status":        map[string]any{"type": "string", "enum": store.ShipStates, "description": "bestellt, etikett (Versandetikett erstellt, noch nicht übergeben), versendet, verzoegert, in_zustellung, zustellversuch (gescheitert, neuer Versuch), abholbereit (Filiale/Packstation), zugestellt (abgegeben, auch beim Nachbarn), ruecksendung (zurück an Absender), storniert, problem (beschädigt, verloren, sonstiges)"},
				"status_text":   map[string]any{"type": "string", "description": "Stand in einem Satz, z. B. „Beim Nachbarn Nr. 5 abgegeben“ oder „Zustellung verschiebt sich auf Montag“; eine Nachricht des Zustellers wörtlich anhängen („Nachricht des Zustellers: …“)"},
				"status_zeit":   map[string]any{"type": "string", "description": "Zeitpunkt des Stands JJJJ-MM-TTTHH:MM (Ortszeit); leer = jetzt"},
				"erwartet":      map[string]any{"type": "string", "description": "Voraussichtliche Zustellung JJJJ-MM-TT"},
				"lieferadresse": map[string]any{"type": "string", "description": "Lieferanschrift als Postadresse in einer Zeile „Straße Hausnummer, PLZ Ort“ (Packstation: „Packstation Nummer, PLZ Ort“), ohne Empfängername. Immer mitgeben, wenn die Mail sie nennt; nie ein Ablageort."},
				"ablageort":     map[string]any{"type": "string", "description": "Wo das Paket abgelegt oder abgegeben wurde, z. B. „im Schuppen“, „beim Nachbarn Nr. 5“"},
				"details":       map[string]any{"type": "string", "description": "Alles Weitere aus der Mail als Text, Links als vollständige URL: Sendungsverfolgung, Bestellung im Shop, Summe, Versandkosten, Abholort und -frist, Zahlart (Lieferadresse und Ablageort in eigenen Feldern). Wird Eckdaten und Links der Notiz."},
				"bilder": map[string]any{"type": "array", "description": "Optional, höchstens 4: Produktfotos aus der Mail (src des img-Tags, direkte Bildadresse .jpg/.png/.webp). Werden in der Notiz als Bild gespeichert. Keine Logos, Banner, Icons oder Tracking-Pixel.", "items": map[string]any{"type": "object", "required": []string{"url"}, "properties": map[string]any{
					"url":   map[string]any{"type": "string", "description": "Vollständige Bildadresse"},
					"titel": map[string]any{"type": "string", "description": "Artikelname, den das Bild zeigt"}}}},
			}}},
		}},
	},
	{
		"name":        "notizen_suchen",
		"description": "Volltextsuche in allen Notizen, Terminen und Planungen (Titel, Text, Wortlaut, Tags). Liefert Nummer, Art, Titel und Fundstelle; Details mit notiz_lesen.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"suche"}, "properties": map[string]any{
			"suche": map[string]any{"type": "string", "description": "Suchbegriffe (alle müssen vorkommen) oder eine Nummer wie \"#63\""},
		}},
	},
	{
		"name":        "notiz_lesen",
		"description": "Volltext einer Notiz, eines Termins oder einer Planung über die Nummer (#63), auch wenn sie in keiner Liste steht.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"nummern"}, "properties": map[string]any{
			"nummern": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Nummern wie \"#63\""},
		}},
	},
}

func mcpWhen(t time.Time) string {
	return i18n.Weekday(t.Weekday()) + ", " + i18n.Date(t)

}

func (a *App) mcpAppointments(days, past int) (string, error) {
	jobs, err := a.DB.Appointments(true)
	if err != nil {
		return "", err
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var b strings.Builder
	fmt.Fprintf(&b, a.T("Heute ist %s, %s Uhr.\n\n"), mcpWhen(now), now.Format("15:04"))
	n := 0
	for _, j := range jobs {
		t := time.UnixMilli(j.TerminAt)
		end := appointmentEnd(j)
		upcoming := end > now.UnixMilli()
		missed := !upcoming && j.DoneAt == 0
		switch {
		case upcoming:
			if days > 0 && !t.Before(today.AddDate(0, 0, days+1)) {
				continue
			}
		case missed:
			if past > 0 && t.Before(today.AddDate(0, 0, -past)) {
				continue
			}
		default: // vergangen und bestätigt
			if past <= 0 || t.Before(today.AddDate(0, 0, -past)) {
				continue
			}
		}
		when := mcpWhen(t)
		if j.TerminAllDay {
			when += a.T(", ganztägig")
		} else {
			when += ", " + a.Tf("%s Uhr", t.Format("15:04"))
		}
		fmt.Fprintf(&b, a.T("- #%d %s – %s"), j.Nr, shortTitle(j.Title), when)
		if d := parseDictation(j.Result); d != nil && d.Termin != nil && d.Termin.Ort != "" {
			fmt.Fprintf(&b, a.T(" · Ort: %s"), d.Termin.Ort)
		}
		switch {
		case missed:
			b.WriteString(a.T(" [verpasst, nicht bestätigt]"))
		case !upcoming:
			b.WriteString(" [vorbei]")
		}
		b.WriteString("\n")
		n++
	}
	if n == 0 {
		b.WriteString(a.T("Keine Termine im gewählten Zeitraum."))
	}
	return strings.TrimSpace(b.String()), nil
}

// mcpSearch nutzt die Suche der Web-App (gleiche Treffer und Reihenfolge).
func (a *App) mcpSearch(q string) string {
	rec := httptest.NewRecorder()
	a.handleSearch(rec, httptest.NewRequest("GET", "/api/suche?q="+url.QueryEscape(q), nil))
	var out struct {
		Treffer []map[string]any `json:"treffer"`
		Mehr    bool             `json:"mehr"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		return a.T("Suche fehlgeschlagen")
	}
	if len(out.Treffer) == 0 {
		return a.Tf("Keine Treffer für „%s“ (mindestens 2 Zeichen).", q)
	}
	var b strings.Builder
	// Die Suche liefert seitenweise (50, neueste zuerst); mehr = es gibt ältere Treffer.
	n := strconv.Itoa(len(out.Treffer))
	if out.Mehr {
		n += "+"
	}
	fmt.Fprintf(&b, a.T("%s Treffer für „%s“"), n, q)
	if len(out.Treffer) > 30 {
		b.WriteString(a.T(" (die ersten 30)"))
	}
	b.WriteString(":\n")
	for i, t := range out.Treffer {
		if i == 30 {
			break
		}
		art := "notiz"
		if t["typ"] == "planung" {
			art = "planung"
		}
		if _, ok := t["termin"]; ok {
			art = "termin"
		}
		fmt.Fprintf(&b, "- #%v [%s] %v", t["nr"], art, t["titel"])
		if fs, ok := t["fundstellen"].([]any); ok {
			for _, x := range fs {
				if f, ok := x.(map[string]any); ok && f["feld"] != "Titel" {
					fmt.Fprintf(&b, " — %v: %v", f["feld"], f["text"])
				}
			}
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// mcpReadNumbers: Notiz oder Planung je Nummer im Volltext.
func (a *App) mcpReadNumbers(refs []string) (string, error) {
	jobs, err := a.DB.SearchableJobs()
	if err != nil {
		return "", err
	}
	plans, err := a.DB.AllPlannings()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, ref := range refs {
		nr, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(ref), "#"), 10, 64)
		if err != nil {
			fmt.Fprintf(&b, a.T("%s: keine Nummer\n\n"), ref)
			continue
		}
		if text, ok := a.mcpJobByNr(jobs, nr); ok {
			b.WriteString(text + "\n\n")
		} else if text, ok := a.mcpPlanningByNr(plans, nr); ok {
			b.WriteString(text + "\n\n")
		} else {
			fmt.Fprintf(&b, a.T("#%d: nicht gefunden (oder im Papierkorb)\n\n"), nr)
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func (a *App) mcpJobByNr(jobs []*store.Job, nr int64) (string, bool) {
	for _, j := range jobs {
		if j.Nr != nr {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "## #%d %s", j.Nr, shortTitle(j.Title))
		if j.DoneAt > 0 {
			b.WriteString(" [erledigt]")
		}
		fmt.Fprintf(&b, a.T("\nAufgenommen: %s, %s Uhr\n"), mcpWhen(time.UnixMilli(j.ReceivedAt)), time.UnixMilli(j.ReceivedAt).Format("15:04"))
		if j.TerminAt > 0 {
			fmt.Fprintf(&b, a.T("Termin: %s\n"), appointmentText(j))
		}
		b.WriteString("\n")
		if d := parseDictation(j.Result); d != nil && d.Notiz != "" {
			fmt.Fprintf(&b, "%s\n\n", d.Notiz)
		}
		b.WriteString(renderDictation(j))
		return strings.TrimSpace(b.String()), true
	}
	return "", false
}

func (a *App) mcpPlanningByNr(plans []*store.Planning, nr int64) (string, bool) {
	for _, p := range plans {
		if p.Nr != nr {
			continue
		}
		rounds, _ := a.DB.Rounds(p.ID)
		plan := parsePlan(p.Plan)
		if plan == nil {
			return a.Tf("## #%d %s (Planung ohne Stand)", p.Nr, p.Title), true
		}
		return a.Tf("## #%d Planung: %s [%s]\n\n%s", p.Nr, plan.Titel, p.Status, a.renderPlan(plan, rounds)), true
	}
	return "", false
}

// mcpShipments: offene Sendungen (und auf Wunsch die letzten erledigten) als Text.
func (a *App) mcpShipments(withDone bool) (string, error) {
	open, err := a.DB.Shipments(false)
	if err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	var b strings.Builder
	fmt.Fprintf(&b, a.T("Heute: %s")+"\n\n", mcpWhen(time.Now()))
	line := func(sh *store.Shipment) {
		fmt.Fprintf(&b, "- %s [%s] %s: %s", a.mcpNr(sh.JobID), sh.ID, firstNonEmpty(sh.Merchant, sh.Carrier, a.T("Sendung")), shipStatusName(a, sh.Status))
		if sh.OrderNo != "" {
			fmt.Fprintf(&b, " (%s %s)", a.T("Bestellung"), sh.OrderNo)
		}
		if sh.StatusText != "" {
			fmt.Fprintf(&b, " – %s", sh.StatusText)
		}
		if sh.StatusAt > 0 {
			fmt.Fprintf(&b, " (%s)", mcpWhen(time.UnixMilli(sh.StatusAt)))
		}
		var items []string
		for _, it := range sh.Items {
			t := fmt.Sprintf("%d× %s", it.Qty, it.Name)
			if it.Price > 0 {
				t += " " + a.Tf("à %s", strings.Replace(fmt.Sprintf("%.2f", it.Price), ".", ",", 1)+" "+firstNonEmpty(it.Currency, "€"))
			}
			items = append(items, t)
		}
		if len(items) > 0 {
			fmt.Fprintf(&b, "; %s", strings.Join(items, ", "))
		}
		if sh.TrackingNo != "" {
			fmt.Fprintf(&b, "; %s %s", sh.Carrier, sh.TrackingNo)
		}
		if u := a.shipmentLink(sh); u != "" {
			fmt.Fprintf(&b, "; %s", u)
		}
		if sh.ExpectedAt > 0 && sh.Status != store.ShipDelivered {
			fmt.Fprintf(&b, "; "+a.T("erwartet %s"), mcpWhen(time.UnixMilli(sh.ExpectedAt)))
		}
		if sh.Address != "" {
			fmt.Fprintf(&b, "; %s: %s", a.T("Lieferadresse"), sh.Address)
		}
		if p := a.addressProblem(sh.Address); p != "" {
			fmt.Fprintf(&b, "; %s", p)
		}
		if sh.DropPlace != "" {
			fmt.Fprintf(&b, "; %s: %s", a.T("Ablageort"), sh.DropPlace)
		}
		b.WriteString("\n")
	}
	if len(open) == 0 {
		b.WriteString(a.T("Keine offenen Sendungen.") + "\n")
	} else {
		b.WriteString(a.T("Offen:") + "\n")
	}
	for _, sh := range open {
		line(sh)
	}
	if withDone {
		done, err := a.DB.Shipments(true)
		if err != nil {
			return "", a.Errorf("Datenbankfehler")
		}
		if len(done) > 0 {
			b.WriteString("\n" + a.T("Erledigt:") + "\n")
		}
		for i, sh := range done {
			if i >= 20 {
				break
			}
			line(sh)
		}
	}
	return b.String(), nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// mcpReportShipments: sendungen_melden – Pakete anlegen oder aktualisieren; je Paket eine Zeile Ergebnis.
func (a *App) mcpReportShipments(raw json.RawMessage) (string, error) {
	var in struct {
		Pakete []struct {
			ID     string      `json:"id"`
			Neu    bool        `json:"neu"`
			Bilder []shipImage `json:"bilder"`
			mailPackage
		} `json:"pakete"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return "", a.Errorf("Argumente nicht lesbar")
	}
	if len(in.Pakete) == 0 || len(in.Pakete) > 50 {
		return "", a.Errorf("1 bis 50 Pakete angeben")
	}
	var b strings.Builder
	for i, p := range in.Pakete {
		fmt.Fprintf(&b, "%d. ", i+1)
		if !slices.Contains(store.ShipStates, p.Status) {
			fmt.Fprintf(&b, "%s\n", a.T("Unbekannter Status"))
			continue
		}
		pk := p.mailPackage
		pk.Source, pk.ForceNew = "mcp", p.Neu
		now := store.Now()
		var sh *store.Shipment
		var note string
		var err error
		if p.ID != "" {
			if sh, err = a.DB.Shipment(p.ID); err != nil || sh.DeletedAt != 0 {
				fmt.Fprintf(&b, "%s %s\n", a.T("Sendung nicht gefunden:"), p.ID)
				continue
			}
			pk.TrackingNo, pk.Items = store.NormTracking(pk.TrackingNo), cleanShipItems(pk.Items)
			if pk.TrackingNo != "" && pk.TrackingNo != sh.TrackingNo && sh.TrackingNo != "" {
				fmt.Fprintf(&b, "%s\n", a.T("Sendung hat schon eine andere Sendungsnummer"))
				continue
			}
			before := sh.Status
			mergePackage(sh, pk, parseStatusTime(pk.StatusTime, now), true)
			if err = a.storeShipment(sh); err == nil && before == sh.Status && sh.StatusAt != parseStatusTime(pk.StatusTime, now) {
				note = a.T("Stand nicht übernommen: es gibt einen neueren")
			}
		} else {
			existed := map[string]bool{}
			if old, _ := a.DB.ShipmentByTracking(pk.TrackingNo); old != nil {
				existed[old.ID] = true
			}
			sh, note, err = a.applyPackage(context.Background(), nil, pk, now)
			if err == nil && sh != nil && !existed[sh.ID] && sh.CreatedAt >= now {
				note = a.T("angelegt")
			}
		}
		if err != nil {
			return "", a.Errorf("Datenbankfehler")
		}
		if sh == nil {
			fmt.Fprintf(&b, "%s\n", note)
			continue
		}
		if note == "" {
			note = a.T("aktualisiert")
		}
		if err := a.addShipmentDetails(sh, pk.Details); err != nil {
			return "", a.Errorf("Datenbankfehler")
		}
		if strings.TrimSpace(pk.Details) != "" {
			note += " · " + a.T("Details werden ausgewertet")
		}
		if n := a.addShipmentImages(sh, p.Bilder); n > 0 {
			note += " · " + a.Tf("%d Bilder werden geladen", n)
		}
		fmt.Fprintf(&b, "%s [%s] %s: %s – %s\n", a.mcpNr(sh.JobID), sh.ID, firstNonEmpty(sh.Merchant, sh.Carrier, a.T("Sendung")), shipStatusName(a, sh.Status), note)
	}
	return b.String(), nil
}
