package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Sendungsverfolgung (4.9.0): Pakete aus Mails (Bestellung, Versand, Zustellung) mit ihrem letzten Stand. Eine
// Bestellung mit mehreren Paketen hängt über die Bestellnummer zusammen. Erledigt setzt nur der Nutzer.

// Status einer Sendung, in der Reihenfolge des üblichen Verlaufs.
const (
	ShipOrdered   = "bestellt"
	ShipLabel     = "etikett" // Versandetikett erstellt, Übergabe an den Paketdienst noch offen
	ShipShipped   = "versendet"
	ShipDelayed   = "verzoegert" // unterwegs, aber später als angekündigt
	ShipOutForDel = "in_zustellung"
	ShipAttempt   = "zustellversuch" // Zustellung gescheitert, neuer Versuch oder Benachrichtigung
	ShipPickup    = "abholbereit"
	ShipDelivered = "zugestellt"
	ShipReturn    = "ruecksendung" // zurück an den Absender bzw. Rücksendung unterwegs
	ShipCancelled = "storniert"
	ShipProblem   = "problem" // beschädigt, verloren, sonstiges
)

// ShipStates: alle bekannten Status.
var ShipStates = []string{ShipOrdered, ShipLabel, ShipShipped, ShipDelayed, ShipOutForDel, ShipAttempt, ShipPickup, ShipDelivered, ShipReturn, ShipCancelled, ShipProblem}

// ShipItem: ein Artikel einer Sendung.
type ShipItem struct {
	Name  string  `json:"name"`
	Qty   int     `json:"menge"`
	Price float64 `json:"preis,omitempty"` // Einzelpreis; 0 = unbekannt
	// Currency: Währung des Preises als ISO-Kürzel („USD“); "" = Euro. Nie umgerechnet.
	Currency string `json:"waehrung,omitempty"`
}

type Shipment struct {
	ID           string
	Merchant     string
	OrderNo      string
	Carrier      string
	TrackingNo   string
	Items        []ShipItem
	Status       string
	StatusText   string
	StatusAt     int64 // Zeitpunkt des Stands (aus der Mail oder der manuellen Änderung)
	ExpectedAt   int64 // voraussichtliche Zustellung; 0 = unbekannt
	Unclear      string
	StatusSource string // mail | manuell
	DoneAt       int64  // vom Nutzer erledigt; 0 = offen
	CreatedAt    int64
	UpdatedAt    int64
	DeletedAt    int64  // Notiz gelöscht (bleibt als Merker, damit dieselbe Sendungsnummer nicht wiederkommt)
	JobID        string // Notiz der Sendung: trägt Erledigt und Papierkorb (DoneAt/DeletedAt kommen von ihr)
	Address      string // Lieferadresse als Postanschrift („Straße Nr., PLZ Ort“); "" = unbekannt
	DropPlace    string // Ablageort bei der Zustellung („im Schuppen“, „beim Nachbarn Nr. 5“); "" = keiner
}

// Mail: eine übernommene Nachricht des Postfachs (Doppelerkennung über die Message-ID).
type Mail struct {
	MessageID  string // Hash der Message-ID
	UID        uint32
	Sender     string
	Subject    string
	ReceivedAt int64
	JobID      string
	ShipmentID string // letzte Sendung, die diese Mail betraf
	State      string // neu | ok | fehler | quarantaene | werbung (nicht übernommen)
	Error      string
	CreatedAt  int64
}

// shipmentsStep: Stand 4 (4.9.0) – Tabellen der Sendungsverfolgung und des Mail-Eingangs.
func shipmentsStep(tx *sql.Tx, uid int64) error {
	_, err := tx.Exec(fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS shipments (
  id TEXT PRIMARY KEY,
  merchant TEXT NOT NULL DEFAULT '',
  order_no TEXT NOT NULL DEFAULT '',
  carrier TEXT NOT NULL DEFAULT '',
  tracking_no TEXT NOT NULL DEFAULT '',
  items TEXT NOT NULL DEFAULT '[]',
  status TEXT NOT NULL DEFAULT '',
  status_text TEXT NOT NULL DEFAULT '',
  status_at INTEGER NOT NULL DEFAULT 0,
  expected_at INTEGER NOT NULL DEFAULT 0,
  unclear TEXT NOT NULL DEFAULT '',
  status_source TEXT NOT NULL DEFAULT 'mail',
  done_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  deleted_at INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT %[1]d
);
CREATE INDEX IF NOT EXISTS shipments_tracking ON shipments(tracking_no);
CREATE INDEX IF NOT EXISTS shipments_order ON shipments(order_no);
CREATE TABLE IF NOT EXISTS mails (
  message_id TEXT PRIMARY KEY,
  uid INTEGER NOT NULL DEFAULT 0,
  sender TEXT NOT NULL DEFAULT '',
  subject TEXT NOT NULL DEFAULT '',
  received_at INTEGER NOT NULL DEFAULT 0,
  job_id TEXT NOT NULL DEFAULT '',
  shipment_id TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'neu',
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  user_id INTEGER NOT NULL DEFAULT %[1]d
);
CREATE INDEX IF NOT EXISTS mails_job ON mails(job_id);
CREATE INDEX IF NOT EXISTS mails_shipment ON mails(shipment_id);`, uid))
	return err
}

// shipmentAddressStep: Stand 10 (4.11.0) – Lieferadresse und Ablageort je Sendung (shipments.address, drop_place).
func shipmentAddressStep(tx *sql.Tx, _ int64) error {
	for _, c := range []string{"address", "drop_place"} {
		var n int
		tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('shipments') WHERE name = '` + c + `'`).Scan(&n)
		if n == 0 {
			if _, err := tx.Exec(`ALTER TABLE shipments ADD COLUMN ` + c + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	return nil
}

// reCity: fünfstellige PLZ und der Ort dahinter bis Komma oder Zeilenende.
var reCity = regexp.MustCompile(`\b\d{5}\s+([^,\n]+)`)

// ShipCity: Ort der Lieferadresse („Dorfstrasse 171, 17375 Meiersberg“ → „Meiersberg“); ohne PLZ "" (kein Raten).
// Nur die Lieferadresse zählt, nie der Ablageort.
func ShipCity(addr string) string {
	m := reCity.FindAllStringSubmatch(addr, -1)
	if len(m) == 0 {
		return ""
	}
	return strings.Trim(strings.TrimSpace(m[len(m)-1][1]), ".;")
}

// AddCityTag: Ort als Tag an die Liste; alter Ort (bei Ortswechsel) fällt weg. Schreibweise eines vorhandenen
// gleichnamigen Tags (pool) gilt, sonst klein geschrieben wie alle Tags. Ergebnis unverändert, wenn der Ort schon da ist.
func AddCityTag(tags []string, city, old string, pool []string) []string {
	out := make([]string, 0, len(tags)+1)
	for _, t := range tags {
		if old != "" && !strings.EqualFold(old, city) && strings.EqualFold(t, old) {
			continue
		}
		if strings.EqualFold(t, city) {
			city = ""
		}
		out = append(out, t)
	}
	if city != "" {
		city = strings.ToLower(city)
		for _, p := range pool {
			if strings.EqualFold(p, city) {
				city = p
				break
			}
		}
		out = append(out, city)
	}
	return out
}

// shipmentCityTagStep: Stand 12 (5.2.0) – Notizen vorhandener Sendungen bekommen den Ort der Lieferadresse als Tag.
func shipmentCityTagStep(tx *sql.Tx, _ int64) error {
	var pool []string
	seen := map[string]bool{}
	rows, err := tx.Query(`SELECT tags FROM jobs UNION ALL SELECT tags FROM plannings`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return err
		}
		for _, n := range decodeList(t) {
			if !seen[strings.ToLower(n)] {
				seen[strings.ToLower(n)] = true
				pool = append(pool, n)
			}
		}
	}
	rows.Close()
	rows, err = tx.Query(`SELECT j.id, j.tags, sh.address FROM shipments sh JOIN jobs j ON j.id = sh.job_id WHERE sh.address != ''`)
	if err != nil {
		return err
	}
	type upd struct{ id, tags string }
	var ups []upd
	done := map[string]bool{}
	for rows.Next() {
		var id, t, addr string
		if err := rows.Scan(&id, &t, &addr); err != nil {
			rows.Close()
			return err
		}
		city := ShipCity(addr)
		if city == "" || done[id] {
			continue
		}
		done[id] = true
		old := decodeList(t)
		if nt := AddCityTag(old, city, "", pool); len(nt) != len(old) {
			ups = append(ups, upd{id, encodeList(nt)})
		}
	}
	rows.Close()
	for _, u := range ups {
		if _, err := tx.Exec(`UPDATE jobs SET tags = ?, joplin_dirty = 1 WHERE id = ?`, u.tags, u.id); err != nil {
			return err
		}
	}
	return nil
}

// shipmentItemsStep: Stand 5 (4.9.0) – Listenpunkte verweisen auf ihre Sendung (ein Punkt je Artikel).
func shipmentItemsStep(tx *sql.Tx, _ int64) error {
	var n int
	tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('list_items') WHERE name = 'shipment_id'`).Scan(&n)
	if n == 0 {
		if _, err := tx.Exec(`ALTER TABLE list_items ADD COLUMN shipment_id TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`CREATE INDEX IF NOT EXISTS list_items_shipment ON list_items(shipment_id)`)
	return err
}

// shipmentJobStep: Stand 6 (4.9.0) – jede Sendung ist eine Notiz (shipments.job_id); Folgemails hängen an der
// Notiz ihrer Sendung (jobs.parent_id) und stehen nicht eigens im Verlauf.
func shipmentJobStep(tx *sql.Tx, _ int64) error {
	for _, c := range [][2]string{{"shipments", "job_id"}, {"jobs", "parent_id"}} {
		var n int
		tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('` + c[0] + `') WHERE name = '` + c[1] + `'`).Scan(&n)
		if n == 0 {
			if _, err := tx.Exec(`ALTER TABLE ` + c[0] + ` ADD COLUMN ` + c[1] + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(`CREATE INDEX IF NOT EXISTS shipments_job ON shipments(job_id);
CREATE INDEX IF NOT EXISTS jobs_parent ON jobs(parent_id) WHERE parent_id != ''`)
	return err
}

// NormTracking: Sendungsnummer ohne Leerzeichen, in Großbuchstaben (so vergleichen Mails von Händler und Paketdienst gleich).
func NormTracking(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

const shipCols = `id, merchant, order_no, carrier, tracking_no, items, status, status_text, status_at, expected_at, unclear,
	status_source, done_at, created_at, updated_at, deleted_at, job_id, address, drop_place`

// shipFrom: Sendungen mit Erledigt und Papierkorb ihrer Notiz (ohne Notiz – vor dem Nachtrag – die eigenen Spalten).
// Mit der Notiz geht die Sendung endgültig (Fremdschlüssel), job_id zeigt also immer auf eine vorhandene Notiz.
const shipFrom = `(SELECT s.id, s.merchant, s.order_no, s.carrier, s.tracking_no, s.items, s.status, s.status_text, s.status_at,
	s.expected_at, s.unclear, s.status_source, s.created_at, s.updated_at, COALESCE(s.job_id, '') AS job_id, s.address, s.drop_place,
	CASE WHEN s.job_id IS NULL THEN s.done_at ELSE j.erledigt_at END AS done_at,
	CASE WHEN s.job_id IS NULL THEN s.deleted_at ELSE j.deleted_at END AS deleted_at
	FROM shipments s LEFT JOIN jobs j ON j.id = s.job_id) x`

func scanShipment(sc interface{ Scan(...any) error }) (*Shipment, error) {
	var s Shipment
	var items string
	if err := sc.Scan(&s.ID, &s.Merchant, &s.OrderNo, &s.Carrier, &s.TrackingNo, &items, &s.Status, &s.StatusText, &s.StatusAt,
		&s.ExpectedAt, &s.Unclear, &s.StatusSource, &s.DoneAt, &s.CreatedAt, &s.UpdatedAt, &s.DeletedAt, &s.JobID, &s.Address, &s.DropPlace); err != nil {
		return nil, err
	}
	if json.Unmarshal([]byte(items), &s.Items) != nil || s.Items == nil {
		s.Items = []ShipItem{}
	}
	return &s, nil
}

func (s *Store) queryShipments(q string, args ...any) ([]*Shipment, error) {
	rows, err := s.DB.Query(`SELECT `+shipCols+` FROM `+shipFrom+` `+q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Shipment{}
	for rows.Next() {
		sh, err := scanShipment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// Shipment liefert eine Sendung (auch gelöschte); sql.ErrNoRows, wenn es sie nicht gibt.
func (s *Store) Shipment(id string) (*Shipment, error) {
	return scanShipment(s.DB.QueryRow(`SELECT `+shipCols+` FROM `+shipFrom+` WHERE id = ?`, id))
}

// Shipments: sichtbare Sendungen; done=false nur offene (neueste zuerst), done=true nur erledigte (zuletzt erledigt zuerst).
func (s *Store) Shipments(done bool) ([]*Shipment, error) {
	if done {
		return s.queryShipments(`WHERE deleted_at = 0 AND done_at > 0 ORDER BY done_at DESC`)
	}
	return s.queryShipments(`WHERE deleted_at = 0 AND done_at = 0 ORDER BY status_at DESC, created_at DESC`)
}

// ShipmentByTracking sucht über die (normalisierte) Sendungsnummer, auch unter gelöschten; nil = keine.
func (s *Store) ShipmentByTracking(no string) (*Shipment, error) {
	if no = NormTracking(no); no == "" {
		return nil, nil
	}
	sh, err := scanShipment(s.DB.QueryRow(`SELECT `+shipCols+` FROM `+shipFrom+` WHERE tracking_no = ? ORDER BY deleted_at, created_at LIMIT 1`, no))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return sh, err
}

// ShipmentsOfJob: Sendungen einer Notiz, älteste zuerst.
func (s *Store) ShipmentsOfJob(jobID string) ([]*Shipment, error) {
	return s.queryShipments(`WHERE job_id = ? ORDER BY created_at`, jobID)
}

// ShipmentsWithoutJob: Sendungen vor Stand 6, noch ohne Notiz (auch gelöschte).
func (s *Store) ShipmentsWithoutJob() ([]*Shipment, error) {
	return s.queryShipments(`WHERE job_id = '' ORDER BY created_at`) // job_id aus shipFrom: '' = NULL
}

// ShipmentsByOrder: sichtbare Sendungen einer Bestellnummer (ohne Groß-/Kleinschreibung), älteste zuerst.
func (s *Store) ShipmentsByOrder(orderNo string) ([]*Shipment, error) {
	if orderNo = strings.TrimSpace(orderNo); orderNo == "" {
		return []*Shipment{}, nil
	}
	return s.queryShipments(`WHERE deleted_at = 0 AND order_no = ? COLLATE NOCASE ORDER BY created_at`, orderNo)
}

// SaveShipment legt eine Sendung an oder schreibt sie zurück (Erledigt und Papierkorb trägt die Notiz).
func (s *Store) SaveShipment(sh *Shipment) error {
	now := Now()
	if sh.ID == "" {
		sh.ID = NewID()
	}
	if sh.CreatedAt == 0 {
		sh.CreatedAt = now
	}
	if sh.Items == nil {
		sh.Items = []ShipItem{}
	}
	if sh.StatusSource == "" {
		sh.StatusSource = "mail"
	}
	sh.TrackingNo = NormTracking(sh.TrackingNo)
	sh.UpdatedAt = now
	items, _ := json.Marshal(sh.Items)
	_, err := s.DB.Exec(`INSERT INTO shipments (id, merchant, order_no, carrier, tracking_no, items, status, status_text, status_at,
		expected_at, unclear, status_source, created_at, updated_at, job_id, address, drop_place) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET merchant=excluded.merchant, order_no=excluded.order_no, carrier=excluded.carrier,
		tracking_no=excluded.tracking_no, items=excluded.items, status=excluded.status, status_text=excluded.status_text,
		status_at=excluded.status_at, expected_at=excluded.expected_at, unclear=excluded.unclear,
		status_source=excluded.status_source, updated_at=excluded.updated_at, job_id=excluded.job_id,
		address=excluded.address, drop_place=excluded.drop_place`,
		sh.ID, sh.Merchant, sh.OrderNo, sh.Carrier, sh.TrackingNo, string(items), sh.Status, sh.StatusText, sh.StatusAt,
		sh.ExpectedAt, sh.Unclear, sh.StatusSource, sh.CreatedAt, sh.UpdatedAt, Ref(sh.JobID), sh.Address, sh.DropPlace)
	if err == nil {
		err = syncArt(s.DB, sh.JobID)
	}
	return err
}

// RemoveShipment entfernt eine Sendung ganz (leerer Platzhalter nach einer Teillieferung).
func (s *Store) RemoveShipment(id string) error {
	var job string
	s.DB.QueryRow(`SELECT COALESCE(job_id, '') FROM shipments WHERE id = ?`, id).Scan(&job)
	_, err := s.DB.Exec(`DELETE FROM shipments WHERE id = ?`, id)
	if err == nil {
		err = syncArt(s.DB, job)
	}
	return err
}

// MoveShipmentMails: Mails und Notizen, die auf die Sendung from verweisen, verweisen danach auf to.
func (s *Store) MoveShipmentMails(from, to string) error {
	if _, err := s.DB.Exec(`UPDATE mails SET shipment_id = ? WHERE shipment_id = ?`, to, from); err != nil {
		return err
	}
	_, err := s.DB.Exec(`UPDATE jobs SET result = REPLACE(result, ?, ?) WHERE result LIKE ?`, `"`+from+`"`, `"`+to+`"`, `%"`+from+`"%`)
	return err
}

// SetJobParent hängt eine Notiz an eine andere (Folgemail an die Notiz ihrer Sendung); "" löst sie wieder.
func (s *Store) SetJobParent(id, parent string) error {
	_, err := s.DB.Exec(`UPDATE jobs SET parent_id = ?, updated_at = ? WHERE id = ?`, Ref(parent), Now(), id)
	return err
}

// JobParent: Notiz, an der diese hängt; "" = eigenständig.
func (s *Store) JobParent(id string) (p string) {
	s.DB.QueryRow(`SELECT COALESCE(parent_id, '') FROM jobs WHERE id = ?`, id).Scan(&p)
	return p
}

// JobChildren: angehängte Notizen (Folgemails), älteste zuerst.
func (s *Store) JobChildren(id string) ([]*Job, error) {
	return s.queryJobs(`SELECT `+jobCols+` FROM jobs WHERE parent_id = ? AND deleted_at = 0 ORDER BY received_at`, id)
}

// --- Mails ---

// MailKnown: Mail mit dieser (gehashten) Message-ID schon übernommen.
func (s *Store) MailKnown(id string) (bool, error) {
	var x int
	err := s.DB.QueryRow(`SELECT 1 FROM mails WHERE message_id = ?`, id).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// InsertMail vermerkt eine übernommene Mail; created=false, wenn sie schon da war.
func (s *Store) InsertMail(m *Mail) (created bool, err error) {
	if m.CreatedAt == 0 {
		m.CreatedAt = Now()
	}
	if m.State == "" {
		m.State = "neu"
	}
	res, err := s.DB.Exec(`INSERT OR IGNORE INTO mails (message_id, uid, sender, subject, received_at, job_id, shipment_id, state, error, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, m.MessageID, m.UID, m.Sender, m.Subject, m.ReceivedAt, Ref(m.JobID), Ref(m.ShipmentID), m.State, m.Error, m.CreatedAt)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// MailByJob: Mail, aus der eine Notiz entstand; nil = keine.
func (s *Store) MailByJob(jobID string) (*Mail, error) {
	ms, err := s.queryMails(`WHERE job_id = ? LIMIT 1`, jobID)
	if err != nil || len(ms) == 0 {
		return nil, err
	}
	return ms[0], nil
}

// MailsOfShipment: Mails, die eine Sendung betrafen, älteste zuerst. Nennt eine Mail mehrere Pakete, steht nur das
// erste in mails.shipment_id; die übrigen findet der Verweis im Ergebnis ihrer Notiz ("sendungen":[…]).
func (s *Store) MailsOfShipment(id string) ([]*Mail, error) {
	return s.queryMails(`WHERE shipment_id = ? OR job_id IN (SELECT id FROM jobs WHERE result LIKE ?) ORDER BY received_at`, id, `%"`+id+`"%`)
}

// SetMailResult: Stand nach der Auswertung (erste betroffene Sendung, ok/fehler).
func (s *Store) SetMailResult(jobID, shipmentID, state, errText string) error {
	_, err := s.DB.Exec(`UPDATE mails SET shipment_id = COALESCE(?, shipment_id), state = ?, error = ? WHERE job_id = ?`,
		Ref(shipmentID), state, errText, jobID)
	return err
}

// MailCount zählt die übernommenen Mails (Anzeige des Postfachs).
func (s *Store) MailCount() (n int, err error) {
	err = s.DB.QueryRow(`SELECT COUNT(*) FROM mails WHERE state != 'werbung'`).Scan(&n)
	return n, err
}

// MailByID: Mail zur (gehashten) Message-ID; nil = unbekannt.
func (s *Store) MailByID(id string) (*Mail, error) {
	ms, err := s.queryMails(`WHERE message_id = ? LIMIT 1`, id)
	if err != nil || len(ms) == 0 {
		return nil, err
	}
	return ms[0], nil
}

// SetMailJob hängt eine Mail an eine (neue) Notiz und setzt ihren Stand (Werbung doch übernommen).
func (s *Store) SetMailJob(id, jobID, state string) error {
	_, err := s.DB.Exec(`UPDATE mails SET job_id = ?, state = ?, error = '' WHERE message_id = ?`, Ref(jobID), state, id)
	return err
}

func (s *Store) queryMails(q string, args ...any) ([]*Mail, error) {
	rows, err := s.DB.Query(`SELECT message_id, uid, sender, subject, received_at, COALESCE(job_id, ''), COALESCE(shipment_id, ''), state, error, created_at FROM mails `+q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Mail{}
	for rows.Next() {
		var m Mail
		if err := rows.Scan(&m.MessageID, &m.UID, &m.Sender, &m.Subject, &m.ReceivedAt, &m.JobID, &m.ShipmentID, &m.State, &m.Error, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}
