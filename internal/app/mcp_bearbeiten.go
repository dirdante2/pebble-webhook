package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"pebble-webhook/internal/store"
)

// Notizen und Listenpunkte über den MCP-Server gezielt bearbeiten (Nutzervorgabe 01.12.2026): Werte werden 1:1
// gespeichert, ohne KI (kein Umformulieren, kein Einsortieren); jede Antwort nennt die tatsächlich gespeicherten Werte.
// Menge und Einheit stehen im Text des Punkts („3 m Kabel NYM 3x1,5“).

const mcpItemTextMax = 200

var mcpToolsEdit = []map[string]any{
	{
		"name":        "notiz_bearbeiten",
		"description": "Titel und/oder Text (bereinigter Wortlaut oben in der Notiz) einer Notiz von Hand setzen – ohne KI, wird unverändert gespeichert. Listenpunkte bleiben unberührt. Antwort: die Notiz wie gespeichert.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"nummer"}, "properties": map[string]any{
			"nummer": map[string]any{"type": "string", "description": "Nummer der Notiz wie \"#63\""},
			"titel":  map[string]any{"type": "string", "description": "Neuer Titel (kurz, ohne Datum); weglassen = bleibt"},
			"notiz":  map[string]any{"type": "string", "description": "Neuer Text der Notiz; weglassen = bleibt"},
		}},
	},
	{
		"name":        "punkt_bearbeiten",
		"description": "Einen Listenpunkt umbenennen – ohne KI. Menge und Einheit kommen vorn in den Text („3 m Kabel“). Antwort: Kennung und gespeicherter Text.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"punkt", "bezeichnung"}, "properties": map[string]any{
			"punkt":       map[string]any{"type": "string", "description": "Kennung wie \"#59.2\""},
			"bezeichnung": map[string]any{"type": "string", "description": "Neue Bezeichnung ohne Menge, z. B. \"Kabel NYM 3x1,5\""},
			"menge":       map[string]any{"type": "string", "description": "Optional, z. B. \"3\" oder \"2,5\""},
			"einheit":     map[string]any{"type": "string", "description": "Optional, z. B. \"m\", \"Stk\""},
		}},
	},
	{
		"name":        "punkte_loeschen",
		"description": "Löscht genau die angegebenen Listenpunkte (endgültig); die Notiz und ihre übrigen Punkte bleiben. #59.* löscht alle Punkte der Notiz. Danach verschieben sich die Kennungen: die Antwort nennt die verbleibenden Punkte mit neuer Kennung.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"punkte"}, "properties": map[string]any{
			"punkte": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Kennungen wie \"#59.2\""},
		}},
	},
	{
		"name":        "punkt_hinzufuegen",
		"description": "Hängt einen Listenpunkt an eine Notiz an, in die Liste ihrer übrigen Punkte – ohne KI. Hat die Notiz noch keine Punkte, die Liste angeben. Antwort: neue Kennung und gespeicherter Text.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"nummer", "bezeichnung"}, "properties": map[string]any{
			"nummer":      map[string]any{"type": "string", "description": "Nummer der Notiz wie \"#63\""},
			"bezeichnung": map[string]any{"type": "string", "description": "Bezeichnung ohne Menge, z. B. \"Abzweigdose\""},
			"menge":       map[string]any{"type": "string", "description": "Optional, z. B. \"4\""},
			"einheit":     map[string]any{"type": "string", "description": "Optional, z. B. \"Stk\""},
			"liste":       map[string]any{"type": "string", "description": "Nur wenn die Notiz noch keine Punkte hat: vorhandene Liste als Nummer (\"L12\") oder Name"},
		}},
	},
	{
		"name":        "notiz_loeschen",
		"description": "Legt eine Notiz in den Papierkorb, ihre Listenpunkte gehen mit (in der Web-App samt Punkten wiederherstellbar). Einzelne Punkte entfernt punkte_loeschen.",
		"inputSchema": map[string]any{"type": "object", "required": []string{"nummer"}, "properties": map[string]any{
			"nummer": map[string]any{"type": "string", "description": "Nummer der Notiz wie \"#63\""},
		}},
	},
}

// mcpQty: Menge als Text; Zahlen (auch wenn das Modell eine JSON-Zahl schickt) mit Dezimalkomma.
type mcpQty string

func (q *mcpQty) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*q = mcpQty(strings.TrimSpace(s))
		return nil
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	*q = mcpQty(strings.Replace(strconv.FormatFloat(f, 'f', -1, 64), ".", ",", 1))
	return nil
}

// mcpItemText: „<menge> <einheit> <bezeichnung>“, fehlende Teile entfallen.
func (a *App) mcpItemText(name string, qty mcpQty, unit string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", a.Errorf("Keine Bezeichnung angegeben")
	}
	var parts []string
	for _, p := range []string{string(qty), strings.TrimSpace(unit), name} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	text := strings.Join(parts, " ")
	if len([]rune(text)) > mcpItemTextMax {
		return "", a.Errorf("Punkt zu lang (höchstens %d Zeichen)", mcpItemTextMax)
	}
	return text, nil
}

func (a *App) mcpEdit(name string, raw json.RawMessage) (string, error) {
	var in struct {
		Nummer      string   `json:"nummer"`
		Titel       *string  `json:"titel"`
		Notiz       *string  `json:"notiz"`
		Punkt       string   `json:"punkt"`
		Punkte      []string `json:"punkte"`
		Bezeichnung string   `json:"bezeichnung"`
		Menge       mcpQty   `json:"menge"`
		Einheit     string   `json:"einheit"`
		Liste       string   `json:"liste"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &in) != nil {
		return "", a.Errorf("Argumente nicht lesbar")
	}
	switch name {
	case "notiz_bearbeiten":
		return a.mcpEditNote(in.Nummer, in.Titel, in.Notiz)
	case "punkt_bearbeiten":
		text, err := a.mcpItemText(in.Bezeichnung, in.Menge, in.Einheit)
		if err != nil {
			return "", err
		}
		return a.mcpEditItem(in.Punkt, text)
	case "punkte_loeschen":
		return a.mcpDeleteItems(in.Punkte)
	case "punkt_hinzufuegen":
		text, err := a.mcpItemText(in.Bezeichnung, in.Menge, in.Einheit)
		if err != nil {
			return "", err
		}
		return a.mcpAddItem(in.Nummer, text, in.Liste)
	case "notiz_loeschen":
		return a.mcpDeleteNote(in.Nummer)
	}
	return "", a.Errorf("Unbekanntes Werkzeug: %s", name)
}

// mcpNoteByNr: Notiz zu „#63“ (nicht im Papierkorb).
func (a *App) mcpNoteByNr(ref string) (*store.Job, error) {
	nr, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(ref), "#"), 10, 64)
	if err != nil || nr <= 0 {
		return nil, a.Errorf("Keine gültige Nummer: %s", ref)
	}
	j, err := a.DB.JobByNr(nr)
	if err != nil {
		return nil, a.Errorf("#%d: nicht gefunden (oder im Papierkorb)", nr)
	}
	return j, nil
}

// mcpEditableNote: Notiz zu „#63“, die sich bearbeiten lässt (noteForEdit), mit ihrer Auswertung.
func (a *App) mcpEditableNote(ref string) (*store.Job, *Dictation, error) {
	j, err := a.mcpNoteByNr(ref)
	if err != nil {
		return nil, nil, err
	}
	d, err := a.noteForEdit(j)
	if err != nil {
		return nil, nil, err
	}
	return j, d, nil
}

// mcpSaveNote speichert die Auswertung ohne neue KI-Auswertung und lässt die Joplin-Notiz neu schreiben.
func (a *App) mcpSaveNote(j *store.Job, d *Dictation) error {
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	j.Result = string(data)
	if err := a.DB.SaveJob(j); err != nil {
		return err
	}
	if err := a.DB.MarkJobDirty(j.ID); err != nil {
		return err
	}
	a.changed(j.ID)
	return nil
}

func (a *App) mcpEditNote(ref string, title, text *string) (string, error) {
	j, d, err := a.mcpEditableNote(ref)
	if err != nil {
		return "", err
	}
	if title == nil && text == nil {
		return "", a.Errorf("Nichts zu ändern: titel oder notiz angeben")
	}
	if title != nil {
		t := strings.TrimSpace(*title)
		if t == "" || len([]rune(t)) > 120 {
			return "", a.Errorf("Titel leer oder länger als 120 Zeichen")
		}
		d.Titel, d.TitelOffen = t, false
		j.Title = t + " – " + time.UnixMilli(j.RecordedAt).Format("02.01.2006")
	}
	if text != nil {
		t := strings.TrimSpace(*text)
		if len([]rune(t)) > 10000 {
			return "", a.Errorf("Text zu lang (höchstens 10000 Zeichen)")
		}
		d.Notiz = t
	}
	if err := a.mcpSaveNote(j, d); err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	a.markChanged(j.ID)
	saved, err := a.DB.Job(j.ID)
	if err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	out, _ := a.mcpJobByNr([]*store.Job{saved}, saved.Nr)
	return a.T("Gespeichert:") + "\n\n" + out, nil
}

// mcpRenameDictItem ersetzt bzw. entfernt (to == "") den Punkt mit Text from in der Auswertung der Notiz.
func mcpRenameDictItem(d *Dictation, from, to string) bool {
	for i, p := range d.Punkte {
		if strings.EqualFold(strings.TrimSpace(p.Text), strings.TrimSpace(from)) {
			if to == "" {
				d.Punkte = slices.Delete(d.Punkte, i, i+1)
			} else {
				d.Punkte[i].Text = to
			}
			return true
		}
	}
	return false
}

// mcpSyncDict trägt eine Änderung eines Punkts in die Auswertung seiner Notiz nach (falls er dort steht).
func (a *App) mcpSyncDict(jobID, from, to string) {
	if jobID == "" {
		return
	}
	j, err := a.DB.Job(jobID)
	if err != nil {
		return
	}
	d := parseDictation(j.Result)
	if d == nil || !mcpRenameDictItem(d, from, to) {
		return
	}
	if err := a.mcpSaveNote(j, d); err != nil {
		logf("MCP: Auswertung von %s nachziehen: %v", jobID, err)
	}
}

func (a *App) mcpEditItem(ref, text string) (string, error) {
	_, items, err := a.mcpItems()
	if err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	found, err := mcpFind(items, ref)
	if err != nil {
		return "", err
	}
	if len(found) != 1 {
		return "", a.Errorf("Genau einen Punkt angeben")
	}
	m := found[0]
	for _, o := range items {
		if o.list.ID == m.list.ID && o.item.ID != m.item.ID && strings.EqualFold(strings.TrimSpace(o.item.Text), text) {
			return "", a.Errorf("„%s“ steht schon in der Liste (#%s)", text, o.ref)
		}
	}
	if err := a.DB.SetListItemText(m.item.ID, text); err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	a.mcpSyncDict(m.item.JobID, m.item.Text, text)
	a.markItemChanged(m.item)
	a.listChanged(m.list.ID)
	if m.item.JobID != "" {
		a.changed(m.item.JobID)
		a.DB.MarkJobDirty(m.item.JobID)
	}
	if m.item.PlanningID != "" {
		a.hub.send("planung:" + m.item.PlanningID)
	}
	saved, err := a.DB.ListItem(m.item.ID)
	if err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	return fmt.Sprintf("#%s %s  [%s]%s", m.ref, saved.Text, mcpListLabel(m.list), doneMark(saved)), nil
}

func (a *App) mcpDeleteItems(refs []string) (string, error) {
	if len(refs) == 0 {
		return "", a.Errorf("Keine Punkte angegeben")
	}
	_, items, err := a.mcpItems()
	if err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	// Erst alle Kennungen auflösen: nach dem ersten Löschen verschieben sie sich.
	var b strings.Builder
	var targets []mcpItem
	seen := map[string]bool{}
	for _, ref := range refs {
		found, err := mcpFind(items, ref)
		if err != nil {
			fmt.Fprintf(&b, "%s\n", err)
			continue
		}
		for _, m := range found {
			if !seen[m.item.ID] {
				seen[m.item.ID] = true
				targets = append(targets, m)
			}
		}
	}
	jobs := map[string]bool{}
	var jobOrder []string
	for _, m := range targets {
		if err := a.mcpHandler(a.handleItemDelete, "DELETE", m.item.ID, nil); err != nil {
			fmt.Fprintf(&b, a.T("#%s: FEHLER beim Löschen (%s)\n"), m.ref, err)
			continue
		}
		a.mcpSyncDict(m.item.JobID, m.item.Text, "")
		a.markItemChanged(m.item)
		fmt.Fprintf(&b, a.T("gelöscht: #%s %s\n"), m.ref, m.item.Text)
		if id := m.item.JobID + m.item.PlanningID; id != "" && !jobs[id] {
			jobs[id] = true
			jobOrder = append(jobOrder, id)
		}
	}
	// Verbleibende Punkte der betroffenen Notizen mit neuer Kennung.
	if _, after, err := a.mcpItems(); err == nil {
		for _, id := range jobOrder {
			var rest []string
			nr := int64(0)
			for _, m := range after {
				if m.item.JobID+m.item.PlanningID == id {
					rest = append(rest, fmt.Sprintf("#%s %s%s", m.ref, m.item.Text, doneMark(m.item)))
					nr = m.item.Nr
				}
			}
			if len(rest) == 0 {
				continue
			}
			fmt.Fprintf(&b, "\n"+a.T("Verbleibend in #%d:")+"\n- %s\n", nr, strings.Join(rest, "\n- "))
		}
	}
	return strings.TrimSpace(b.String()), nil
}

// mcpListByRef: vorhandene Liste als „L12“ oder Name (eindeutig).
func (a *App) mcpListByRef(ref string) (*store.List, error) {
	ref = strings.TrimSpace(ref)
	lists, err := a.DB.Lists()
	if err != nil {
		return nil, a.Errorf("Datenbankfehler")
	}
	var named []*store.List
	for _, l := range lists {
		if strings.EqualFold(ref, fmt.Sprintf("L%d", l.Nr)) {
			return l, nil
		}
		if strings.EqualFold(ref, l.Name) {
			named = append(named, l)
		}
	}
	if len(named) == 1 {
		return named[0], nil
	}
	if len(named) > 1 {
		return nil, a.Errorf("Liste „%s“ gibt es mehrfach – als Nummer angeben (listen_struktur)", ref)
	}
	return nil, a.Errorf("Liste „%s“ nicht gefunden (listen_struktur)", ref)
}

func (a *App) mcpAddItem(ref, text, listRef string) (string, error) {
	j, d, err := a.mcpEditableNote(ref)
	if err != nil {
		return "", err
	}
	list, own := a.jobList(j.ID)
	byHand := false
	if list == nil {
		if strings.TrimSpace(listRef) == "" {
			return "", a.Errorf("#%d hat noch keine Listenpunkte – Liste angeben (liste=\"L12\")", j.Nr)
		}
		if list, err = a.mcpListByRef(listRef); err != nil {
			return "", err
		}
		byHand = true
	}
	for _, it := range own {
		if strings.EqualFold(strings.TrimSpace(it.Text), text) {
			return "", a.Errorf("„%s“ steht schon an #%d", text, j.Nr)
		}
	}
	if len(own) >= maxDictItems {
		return "", a.Errorf("#%d hat schon %d Punkte (höchstens %d)", j.Nr, len(own), maxDictItems)
	}
	placed, dups, err := a.addToList(j, list, []DictItem{{Text: text}})
	if err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	if placed == 0 {
		if len(dups) > 0 && dups[0].Nr > 0 {
			return "", a.Errorf("„%s“ steht schon in %s (aus #%d)", dups[0].Text, mcpListLabel(list), dups[0].Nr)
		}
		return "", a.Errorf("„%s“ steht schon in %s", text, mcpListLabel(list))
	}
	d.Punkte = append(d.Punkte, DictItem{Text: text})
	if byHand {
		// Eine spätere Auswertung lässt die Punkte in der gewählten Liste (wie markListByHand).
		d.ListeVonHand, d.Liste, d.Gruppe = list.ID, list.Name, list.Project
	}
	if err := a.mcpSaveNote(j, d); err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	a.markChanged(j.ID)
	_, items, err := a.mcpItems()
	if err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	var b strings.Builder
	for _, m := range items {
		if m.item.JobID != j.ID {
			continue
		}
		mark := ""
		if strings.EqualFold(m.item.Text, text) {
			mark = a.T("  ← neu")
		}
		fmt.Fprintf(&b, "- #%s %s%s%s\n", m.ref, m.item.Text, doneMark(m.item), mark)
	}
	return a.Tf("Punkte von #%d in %s:", j.Nr, mcpListLabel(list)) + "\n" + strings.TrimSpace(b.String()), nil
}

func (a *App) mcpDeleteNote(ref string) (string, error) {
	j, err := a.mcpNoteByNr(ref)
	if err != nil {
		return "", err
	}
	if j.PlanningID != "" {
		return "", a.Errorf("#%d ist eine Runde einer Planung – in der Web-App löschen", j.Nr)
	}
	items, err := a.DB.ItemsByJob(j.ID)
	if err != nil {
		return "", a.Errorf("Datenbankfehler")
	}
	refs, _ := a.DB.ItemRefs()
	if err := a.mcpHandler(a.handleDeleteJob, "DELETE", j.ID, nil); err != nil {
		return "", err
	}
	out := a.Tf("#%d %s liegt im Papierkorb (in der Web-App wiederherstellbar).", j.Nr, shortTitle(j.Title))
	if len(items) == 0 {
		return out + " " + a.T("Sie hatte keine Listenpunkte."), nil
	}
	var lines []string
	for _, it := range items {
		lines = append(lines, fmt.Sprintf("#%s %s", refs[it.ID], it.Text))
	}
	return out + "\n" + a.T("Mit in den Papierkorb gegangen:") + "\n- " + strings.Join(lines, "\n- "), nil
}
