package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"pebble-webhook/internal/openai"
	"pebble-webhook/internal/store"
)

// KI-Anweisung an der Notiz einer Sendung („liegt in der Filiale zur Abholung bereit“): ändert Stand und Daten der
// Sendung selbst. Die Notiz-Auswertung kennt keine Sendungen und würde deren Listenpunkte durch eigene ersetzen.

// shipStateKeep: Status bleibt, wie er ist.
const shipStateKeep = "unveraendert"

var shipInstructSchema = map[string]any{
	"type": "object", "additionalProperties": false, "required": []string{"titel", "notiz", "eckdaten", "sendungen"},
	"properties": map[string]any{
		"titel":    map[string]any{"type": "string"},
		"notiz":    map[string]any{"type": "string"},
		"eckdaten": factsSchema,
		"sendungen": map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []string{"id", "haendler", "bestellnummer", "paketdienst", "sendungsnummer", "artikel", "status", "status_text", "status_zeit", "erwartet", "lieferadresse", "ablageort"},
			"properties": map[string]any{
				"id":             map[string]any{"type": "string"},
				"haendler":       map[string]any{"type": "string"},
				"bestellnummer":  map[string]any{"type": "string"},
				"paketdienst":    map[string]any{"type": "string"},
				"sendungsnummer": map[string]any{"type": "string"},
				"artikel":        shipItemSchema,
				"status":         map[string]any{"type": "string", "enum": append([]string{shipStateKeep}, store.ShipStates...)},
				"status_text":    map[string]any{"type": "string"},
				"status_zeit":    map[string]any{"type": "string"},
				"erwartet":       map[string]any{"type": "string"},
				"lieferadresse":  map[string]any{"type": "string"},
				"ablageort":      map[string]any{"type": "string"},
			}}},
	},
}

const shipInstructInstructions = `Zu einer Notiz gehören eine oder mehrere Sendungen (Bestellung, Paket). Der Nutzer gibt eine Anweisung dazu: meist einen neuen Stand, sonst eine Korrektur. Übernimm sie. Antworte auf Deutsch, ausschließlich im vorgegebenen JSON-Format.
- titel, notiz: passend zum neuen Stand, titel höchstens 6 Wörter ohne Datum, notiz höchstens 3 Sätze; leer = bleibt.
- eckdaten: die vollständige neue Liste, höchstens 12 Paare name/wert (name höchstens 3 Wörter): bisherige behalten, Neues ergänzen (z. B. Abholort, Abholfrist), Überholtes weglassen. Status und seine Zeit nicht aufnehmen, sie stehen an der Sendung.
- sendungen: nur die Sendungen, an denen sich etwas ändert, mit ihrer id. Jedes Feld, das bleibt, leer lassen (artikel als leere Liste, status "unveraendert").
- status: "bestellt", "etikett" (Versandetikett erstellt), "versendet" (unterwegs), "verzoegert", "in_zustellung" (heute in Zustellung), "zustellversuch" (Zustellung gescheitert), "abholbereit" (liegt in Filiale, Paketshop oder Packstation zur Abholung), "zugestellt" (beim Empfänger, Nachbarn oder Ablageort, auch vom Nutzer schon abgeholt), "ruecksendung", "storniert", "problem" (beschädigt, verloren, sonstiges).
- status_text: der neue Stand in einem kurzen Satz mit den Einzelheiten (welche Filiale, bis wann).
- status_zeit: Zeitpunkt des Stands als "JJJJ-MM-TTTHH:MM", wenn die Anweisung ihn nennt, sonst leer. erwartet: neuer Zustelltag als "JJJJ-MM-TT", sonst leer.
- lieferadresse: nur wenn der Nutzer die Lieferanschrift ändert („Straße Hausnummer, PLZ Ort“); nie eine Abholfiliale. ablageort: wo das Paket abgelegt wurde, nie eine Abholfiliale.
- artikel: nur wenn der Nutzer die Artikel ändert, dann alle Artikel der Sendung; preis = Einzelpreis, 0 = unbekannt; waehrung = ISO-Kürzel (EUR, USD …), nie umrechnen.
- Nur was in Anweisung und Eingabe steht; nichts erfinden.`

// instructShipments wendet eine offene KI-Anweisung auf die Sendungen der Notiz an. handled=false: die Notiz trägt
// keine Sendung (oder ist eine Mail ohne offene Anweisung) und läuft den üblichen Weg.
func (a *App) instructShipments(ctx context.Context, j *store.Job) (handled bool, err error) {
	ships, err := a.DB.ShipmentsOfJob(j.ID)
	if err != nil || len(ships) == 0 {
		return false, err
	}
	d := parseDictation(j.Result)
	if d == nil {
		return false, nil
	}
	if !d.AnweisungOffen || len(d.Anweisungen) == 0 {
		// Wortlaut geändert o. ä.: Mails liest die Mail-Auswertung neu, gemeldete Sendungen bleiben, wie sie sind.
		return j.Source != "mail" && !isWebhookShipmentJob(j), nil
	}
	finish := func(hint string) (bool, error) {
		d.AnweisungOffen = false
		if hint != "" && !slices.Contains(d.Hinweise, hint) {
			d.Hinweise = append(d.Hinweise, hint)
		}
		data, err := json.Marshal(d)
		if err == nil {
			j.Result = string(data)
		}
		return true, err
	}
	if j.CostUSD != nil && *j.CostUSD >= a.Cfg.ResearchLimitUSD {
		j.LimitHit = true
		return finish(a.T("Neue Auswertung nicht möglich:") + " " + a.T("Kostenlimit erreicht"))
	}

	at := store.Now()
	if n := len(d.Anweisungen); len(d.AnweisungenZeit) == n && d.AnweisungenZeit[n-1] > 0 {
		at = d.AnweisungenZeit[n-1]
	}
	var cur []map[string]any
	for _, sh := range ships {
		cur = append(cur, map[string]any{"id": sh.ID, "haendler": sh.Merchant, "bestellnummer": sh.OrderNo, "paketdienst": sh.Carrier,
			"sendungsnummer": sh.TrackingNo, "artikel": sh.Items, "status": sh.Status, "status_text": sh.StatusText,
			"lieferadresse": sh.Address, "ablageort": sh.DropPlace})
	}
	in, _ := json.Marshal(map[string]any{"titel": d.Titel, "notiz": d.Notiz, "eckdaten": d.Eckdaten, "sendungen": cur})
	res, err := a.respond(ctx, openai.Request{Prompt: "sendung_anweisung", Instructions: shipInstructInstructions, MaxOutputTokens: 2000,
		SchemaName: "sendung_anweisung", Schema: shipInstructSchema,
		Input: fmt.Sprintf("Heute ist der %s.\nNotiz #%d:\n%s\n\nAnweisung des Nutzers [%s]:\n%s", time.Now().Format("02.01.2006"), j.Nr, in, givenHint(at), d.Anweisungen[len(d.Anweisungen)-1])})
	var out struct {
		Titel     string `json:"titel"`
		Notiz     string `json:"notiz"`
		Eckdaten  []Fact `json:"eckdaten"`
		Sendungen []struct {
			ID string `json:"id"`
			mailPackage
		} `json:"sendungen"`
	}
	if err == nil {
		addCost(&j.CostUSD, res.Cost)
		if err = json.Unmarshal([]byte(res.Text), &out); err != nil {
			err = fmt.Errorf("Auswertung nicht lesbar: %w", err)
		}
	}
	if err != nil {
		if j.Attempts+1 < a.Cfg.MaxAttempts {
			return true, err
		}
		return finish(a.T("Neue Auswertung nicht möglich:") + " " + err.Error())
	}

	// Altfall: Eine frühere Anweisung lief durch die Notiz-Auswertung und legte Punkte ohne Sendung an.
	if d.Art != "sendung" {
		if err := a.dropNoteItems(j.ID); err != nil {
			return true, err
		}
		d.Art, d.ArtKI, d.Entscheidung = "sendung", "", nil
		d.Liste, d.Gruppe, d.Punkte, d.Doppelt = "", "", []DictItem{}, nil
	}

	hint := ""
	d.Sendungen = nil
	for _, sh := range ships {
		d.Sendungen = append(d.Sendungen, sh.ID)
		prev := *sh
		for _, c := range out.Sendungen {
			if c.ID != sh.ID {
				continue
			}
			if no := store.NormTracking(c.TrackingNo); no != "" && no != sh.TrackingNo {
				other, err := a.DB.ShipmentByTracking(no)
				if err != nil {
					return true, err
				}
				if other != nil && other.ID != sh.ID {
					hint = a.T("Diese Sendungsnummer hat schon eine andere Sendung")
					c.TrackingNo = ""
				}
			}
			instructShipment(sh, c.mailPackage, at)
		}
		if err := a.DB.SaveShipment(sh); err != nil {
			return true, err
		}
		if err := a.syncShipmentItems(sh); err != nil {
			return true, err
		}
		a.tagShipmentCity(&prev, sh)
	}
	if t := strings.Trim(store.Preview(out.Titel, 80), "\"„“. "); t != "" {
		d.Titel = t
		j.Title = t + " – " + time.UnixMilli(j.RecordedAt).Format("02.01.2006")
	}
	if t := clipText(out.Notiz, 600); t != "" {
		d.Notiz = t
	}
	if f := cleanFacts(out.Eckdaten, 12); len(f) > 0 {
		d.Eckdaten = f
	}
	return finish(hint)
}

// instructShipment übernimmt, was der Nutzer angewiesen hat. Anders als bei Mails (mergePackage) überschreibt es
// Vorhandenes; Leeres bleibt. Der Stand gilt als von Hand gesetzt, bis eine neuere Meldung kommt.
func instructShipment(sh *store.Shipment, p mailPackage, at int64) {
	for _, f := range []struct {
		dst *string
		v   string
		max int
	}{{&sh.Merchant, p.Merchant, 120}, {&sh.OrderNo, p.OrderNo, 80}, {&sh.Carrier, p.Carrier, 60}, {&sh.TrackingNo, store.NormTracking(p.TrackingNo), 60}, {&sh.Address, cleanAddress(p.Address), 160}} {
		if v := store.Preview(strings.TrimSpace(f.v), f.max); v != "" {
			*f.dst = v
		}
	}
	if items := cleanShipItems(p.Items); len(items) > 0 {
		sh.Items = keepPrices(sh.Items, items)
	}
	if exp := parseExpected(p.Expected); exp > 0 {
		sh.ExpectedAt = exp
	}
	text, drop := store.Preview(strings.TrimSpace(p.StatusText), 300), store.Preview(strings.TrimSpace(p.DropPlace), 120)
	newState := slices.Contains(store.ShipStates, p.Status) && p.Status != sh.Status
	if drop != "" || newState {
		sh.DropPlace = drop // Ablageort gehört zum Stand
	}
	if newState || (text != "" && text != sh.StatusText) {
		if newState {
			sh.Status = p.Status
		}
		// Das Wort des Nutzers gilt auch, wenn die genannte Zeit vor dem bisherigen Stand liegt.
		t := parseStatusTime(p.StatusTime, at)
		if t < sh.StatusAt {
			t = max(at, sh.StatusAt)
		}
		sh.StatusText, sh.StatusAt, sh.StatusSource = text, t, "manuell"
	}
	sh.Unclear = ""
}
