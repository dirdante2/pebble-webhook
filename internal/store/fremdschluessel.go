package store

import (
	"database/sql"
	"fmt"
	"log"
	"slices"
	"strings"
)

// Fremdschlüssel (Stand 11, 5.0.0): jeder Verweis zwischen Tabellen ist ein echter FOREIGN KEY. „Kein Verweis“ ist
// NULL (nicht mehr ''), geschrieben über Ref, gelesen über COALESCE(spalte, ''). SQLite prüft sie bei jeder Änderung
// (PRAGMA foreign_keys ist im Treiber an und wird in openSQLite zusätzlich gesetzt).
//
// Was beim Löschen mit den Kindzeilen geschieht:
//   - CASCADE: Teil der Elternzeile (Listenpunkt, Termin, Sendung, Protokoll eines Agent-Auftrags, Anmeldung eines Nutzers).
//   - SET NULL: eigenständige Zeile, die nur den Verweis verliert (Mail, Agent-Auftrag, Folgemail, Liste ohne Gruppe).
//   - RESTRICT: das Löschen scheitert, solange Kinder da sind (Runden einer Planung haben Aufnahmen, die der Code
//     erst wegräumen muss; Ringe werden nie gelöscht).
//
// Bewusst ohne Fremdschlüssel: jobs.force_planning (Wert „neu“ ist keine Id), ring_recordings.job_id (bleibt nach dem
// endgültigen Löschen als Nutzungsprotokoll), suche.ref (FTS-Tabelle), system.db ai_requests.user_id/entry_id
// (Kostenprotokoll; entry_id liegt in der daten.db des Nutzers).

// fkTable: Zielform einer Tabelle mit Fremdschlüsseln. body: Spalten und Schlüssel ({uid} = Nutzer-Id als Vorgabe
// für user_id); nullable: Verweisspalten, deren Leerwert (leerer Text bzw. 0) zu NULL wird; indexes: alle Indizes der Tabelle.
type fkTable struct {
	name     string
	body     string
	nullable map[string]string // Spalte → Leerwert im Altbestand ('' oder 0)
	indexes  []string
}

var userFKTables = []fkTable{
	{name: "lists", body: `
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  project TEXT REFERENCES list_groups(name) ON UPDATE CASCADE ON DELETE SET NULL,
  joplin_id TEXT NOT NULL,
  joplin_dirty INTEGER NOT NULL DEFAULT 0,
  joplin_pushed_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  described_at INTEGER NOT NULL DEFAULT 0,
  nr INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT {uid}`,
		nullable: map[string]string{"project": "''"},
		indexes: []string{
			// Gruppe + Name eindeutig; ohne Gruppe zählt NULL wie '' (sonst wären zwei gleichnamige Listen ohne Gruppe erlaubt).
			`CREATE UNIQUE INDEX lists_gruppe_name ON lists(COALESCE(project, ''), name)`,
			`CREATE INDEX lists_project ON lists(project)`,
		}},
	{name: "jobs", body: `
  id TEXT PRIMARY KEY,
  delivery_id TEXT NOT NULL UNIQUE,
  source TEXT NOT NULL,
  trigger TEXT NOT NULL DEFAULT '',
  mode TEXT NOT NULL,
  is_test INTEGER NOT NULL DEFAULT 0,
  recorded_at INTEGER NOT NULL,
  received_at INTEGER NOT NULL,
  audio_path TEXT NOT NULL DEFAULT '',
  audio_mime TEXT NOT NULL DEFAULT '',
  audio_deleted_at INTEGER NOT NULL DEFAULT 0,
  pebble_text TEXT NOT NULL DEFAULT '',
  transcript TEXT NOT NULL DEFAULT '',
  transcript_source TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  failed INTEGER NOT NULL DEFAULT 0,
  attempts INTEGER NOT NULL DEFAULT 0,
  next_try_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  planning_id TEXT REFERENCES plannings(id) ON DELETE RESTRICT,
  round_no INTEGER NOT NULL DEFAULT 0,
  assign_how TEXT NOT NULL DEFAULT '',
  force_planning TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL DEFAULT '',
  cost_usd REAL,
  cost_transcribe_usd REAL,
  cost_aux_usd REAL,
  limit_hit INTEGER NOT NULL DEFAULT 0,
  joplin_id TEXT NOT NULL DEFAULT '',
  joplin_pushed_at INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  tags TEXT NOT NULL DEFAULT '[]',
  tag_suggestions TEXT NOT NULL DEFAULT '[]',
  joplin_tags TEXT NOT NULL DEFAULT '[]',
  joplin_dirty INTEGER NOT NULL DEFAULT 0,
  empty INTEGER NOT NULL DEFAULT 0,
  failed_at INTEGER NOT NULL DEFAULT 0,
  nr INTEGER NOT NULL DEFAULT 0,
  deleted_at INTEGER NOT NULL DEFAULT 0,
  read_at INTEGER NOT NULL DEFAULT 0,
  erledigt_at INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT {uid},
  parent_id TEXT REFERENCES jobs(id) ON DELETE SET NULL,
  art TEXT NOT NULL DEFAULT 'notiz'`,
		nullable: map[string]string{"planning_id": "''", "parent_id": "''"},
		indexes: []string{
			`CREATE INDEX jobs_received ON jobs(received_at)`,
			`CREATE INDEX jobs_planning ON jobs(planning_id, round_no)`,
			`CREATE INDEX jobs_parent ON jobs(parent_id) WHERE parent_id IS NOT NULL`,
			`CREATE INDEX jobs_verlauf ON jobs(planning_id, parent_id, deleted_at, received_at, art, mode, erledigt_at, read_at, empty)`,
		}},
	{name: "appointments", body: `
  job_id TEXT PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
  starts_at INTEGER NOT NULL,
  all_day INTEGER NOT NULL DEFAULT 0,
  remind_at INTEGER NOT NULL DEFAULT 0,
  reminded_at INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT {uid}`,
		indexes: []string{
			`CREATE INDEX appointments_start ON appointments(starts_at)`,
			`CREATE INDEX appointments_remind ON appointments(remind_at) WHERE remind_at > 0 AND reminded_at = 0`,
		}},
	{name: "shipments", body: `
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
  user_id INTEGER NOT NULL DEFAULT {uid},
  job_id TEXT REFERENCES jobs(id) ON DELETE CASCADE,
  address TEXT NOT NULL DEFAULT '',
  drop_place TEXT NOT NULL DEFAULT ''`,
		nullable: map[string]string{"job_id": "''"},
		indexes: []string{
			`CREATE INDEX shipments_tracking ON shipments(tracking_no)`,
			`CREATE INDEX shipments_order ON shipments(order_no)`,
			`CREATE INDEX shipments_job ON shipments(job_id)`,
		}},
	{name: "list_items", body: `
  id TEXT PRIMARY KEY,
  list_id TEXT NOT NULL REFERENCES lists(id) ON DELETE CASCADE,
  job_id TEXT REFERENCES jobs(id) ON DELETE CASCADE,
  text TEXT NOT NULL,
  done_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  planning_id TEXT REFERENCES plannings(id) ON DELETE CASCADE,
  deleted_at INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT {uid},
  shipment_id TEXT REFERENCES shipments(id) ON DELETE CASCADE`,
		nullable: map[string]string{"job_id": "''", "planning_id": "''", "shipment_id": "''"},
		indexes: []string{
			`CREATE INDEX list_items_list ON list_items(list_id)`,
			`CREATE INDEX list_items_job ON list_items(job_id)`,
			`CREATE INDEX list_items_planning ON list_items(planning_id)`,
			`CREATE INDEX list_items_done ON list_items(list_id, deleted_at, done_at)`,
			`CREATE INDEX list_items_shipment ON list_items(shipment_id)`,
		}},
	{name: "mails", body: `
  message_id TEXT PRIMARY KEY,
  uid INTEGER NOT NULL DEFAULT 0,
  sender TEXT NOT NULL DEFAULT '',
  subject TEXT NOT NULL DEFAULT '',
  received_at INTEGER NOT NULL DEFAULT 0,
  job_id TEXT REFERENCES jobs(id) ON DELETE SET NULL,
  shipment_id TEXT REFERENCES shipments(id) ON DELETE SET NULL,
  state TEXT NOT NULL DEFAULT 'neu',
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  user_id INTEGER NOT NULL DEFAULT {uid}`,
		nullable: map[string]string{"job_id": "''", "shipment_id": "''"},
		indexes: []string{
			`CREATE INDEX mails_job ON mails(job_id)`,
			`CREATE INDEX mails_shipment ON mails(shipment_id)`,
		}},
	{name: "agent_tasks", body: `
  id TEXT PRIMARY KEY,
  job_id TEXT REFERENCES jobs(id) ON DELETE SET NULL,
  text TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'wartet',
  result TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  cost REAL NOT NULL DEFAULT 0,
  cancel_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT {uid}`,
		nullable: map[string]string{"job_id": "''"},
		indexes: []string{
			`CREATE INDEX agent_tasks_created ON agent_tasks(created_at)`,
			`CREATE INDEX agent_tasks_job ON agent_tasks(job_id)`,
		}},
	{name: "agent_events", body: `
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id TEXT NOT NULL REFERENCES agent_tasks(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  approval_id TEXT NOT NULL DEFAULT '',
  decision TEXT NOT NULL DEFAULT '',
  decided_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  user_id INTEGER NOT NULL DEFAULT {uid},
  explanation TEXT NOT NULL DEFAULT ''`,
		indexes: []string{
			`CREATE INDEX agent_events_task ON agent_events(task_id, id)`,
			`CREATE INDEX agent_events_approval ON agent_events(approval_id)`,
		}},
	{name: "ring_recordings", body: `
  job_id TEXT PRIMARY KEY,
  ring_nr INTEGER NOT NULL REFERENCES rings(nr) ON DELETE RESTRICT,
  hardware_id TEXT NOT NULL DEFAULT '',
  received_at INTEGER NOT NULL,
  seconds REAL NOT NULL DEFAULT -1,
  seconds_source TEXT NOT NULL DEFAULT '',
  mode TEXT NOT NULL DEFAULT '',
  trigger TEXT NOT NULL DEFAULT '',
  origin TEXT NOT NULL DEFAULT 'eingang',
  deleted_at INTEGER NOT NULL DEFAULT 0,
  empty INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT {uid}`,
		indexes: []string{
			`CREATE INDEX ring_recordings_ring ON ring_recordings(ring_nr, received_at)`,
		}},
}

// userCleanup: Altlasten vor dem Umbau, die ein Fremdschlüssel nicht mehr zuließe. Jede Zeile wird mit ihrer Zahl
// protokolliert – nichts verschwindet unbemerkt.
var userCleanup = []struct{ what, q string }{
	// Punkte einer Notiz bzw. Planung im Papierkorb, die nicht mit dorthin kamen (angelegt, während die Notiz schon
	// gelöscht war): bekommen ihren Stempel und kommen beim Wiederherstellen mit zurück.
	{"Listenpunkte gelöschter Notizen in den Papierkorb", `UPDATE list_items SET deleted_at = (SELECT deleted_at FROM jobs WHERE id = list_items.job_id)
		WHERE deleted_at = 0 AND job_id != '' AND EXISTS (SELECT 1 FROM jobs WHERE id = list_items.job_id AND deleted_at > 0)`},
	{"Listenpunkte gelöschter Planungen in den Papierkorb", `UPDATE list_items SET deleted_at = (SELECT deleted_at FROM plannings WHERE id = list_items.planning_id)
		WHERE deleted_at = 0 AND planning_id != '' AND EXISTS (SELECT 1 FROM plannings WHERE id = list_items.planning_id AND deleted_at > 0)`},
	{"Gruppen ohne Eintrag angelegt", `INSERT OR IGNORE INTO list_groups (name) SELECT DISTINCT project FROM lists WHERE project != ''
		AND NOT EXISTS (SELECT 1 FROM list_groups g WHERE g.name = lists.project)`},
	{"Termine endgültig gelöschter Notizen entfernt", `DELETE FROM appointments WHERE job_id NOT IN (SELECT id FROM jobs)`},
	{"Sendungen endgültig gelöschter Notizen entfernt", `DELETE FROM shipments WHERE job_id != '' AND job_id NOT IN (SELECT id FROM jobs)`},
	{"Listenpunkte ohne Liste, Notiz, Planung oder Sendung entfernt", `DELETE FROM list_items WHERE list_id NOT IN (SELECT id FROM lists)
		OR (job_id != '' AND job_id NOT IN (SELECT id FROM jobs))
		OR (planning_id != '' AND planning_id NOT IN (SELECT id FROM plannings))
		OR (shipment_id != '' AND shipment_id NOT IN (SELECT id FROM shipments))`},
	{"Mails: Verweis auf gelöschte Notiz geleert", `UPDATE mails SET job_id = '' WHERE job_id != '' AND job_id NOT IN (SELECT id FROM jobs)`},
	{"Mails: Verweis auf gelöschte Sendung geleert", `UPDATE mails SET shipment_id = '' WHERE shipment_id != '' AND shipment_id NOT IN (SELECT id FROM shipments)`},
	{"Folgemails: Verweis auf gelöschte Notiz geleert", `UPDATE jobs SET parent_id = '' WHERE parent_id != '' AND parent_id NOT IN (SELECT id FROM jobs)`},
	{"Agent-Aufträge: Verweis auf gelöschte Notiz geleert", `UPDATE agent_tasks SET job_id = '' WHERE job_id != '' AND job_id NOT IN (SELECT id FROM jobs)`},
	{"Agent-Protokolle ohne Auftrag entfernt", `DELETE FROM agent_events WHERE task_id NOT IN (SELECT id FROM agent_tasks)`},
}

// foreignKeyStep: Stand 11 (5.0.0) – echte Fremdschlüssel in der daten.db eines Nutzers. Läuft mit ausgeschalteten
// Fremdschlüsseln (migrateStep), deren Prüfung vor dem Commit leer sein muss.
func foreignKeyStep(tx *sql.Tx, uid int64) error {
	for _, c := range userCleanup {
		res, err := tx.Exec(c.q)
		if err != nil {
			return fmt.Errorf("%s: %w", c.what, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			log.Printf("Schema 11 (Nutzer %d): %s: %d", uid, c.what, n)
		}
	}
	// Runden ohne Planung lassen sich weder zuordnen noch sinnvoll lösen (ihre Aufnahme hängt an ihnen): nicht raten,
	// sondern anhalten – die Datenbank bleibt auf Stand 10.
	var lost int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM jobs WHERE planning_id != '' AND planning_id NOT IN (SELECT id FROM plannings)`).Scan(&lost); err != nil {
		return err
	}
	if lost > 0 {
		return fmt.Errorf("%d Planungsrunden verweisen auf eine fehlende Planung", lost)
	}
	for _, t := range userFKTables {
		if err := rebuildTable(tx, t, uid); err != nil {
			return fmt.Errorf("%s: %w", t.name, err)
		}
	}
	return nil
}

var systemFKTables = []fkTable{
	{name: "passkeys", body: `
  id TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  credential TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0`,
		indexes: []string{`CREATE INDEX passkeys_user ON passkeys(user_id)`}},
	{name: "sessions", body: `
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  passkey_id TEXT NOT NULL REFERENCES passkeys(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL`,
		indexes: []string{`CREATE INDEX sessions_user ON sessions(user_id)`, `CREATE INDEX sessions_passkey ON sessions(passkey_id)`}},
	{name: "enroll_tokens", body: `
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,
  purpose TEXT NOT NULL DEFAULT 'geraet',
  name TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL`,
		// Einladung: noch kein Nutzer (bisher 0).
		nullable: map[string]string{"user_id": "0"},
		indexes:  []string{`CREATE INDEX enroll_tokens_user ON enroll_tokens(user_id)`}},
	{name: "user_tokens", body: `
  id TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  label TEXT NOT NULL DEFAULT '',
  client_id TEXT NOT NULL DEFAULT '',
  grant_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0`,
		indexes: []string{`CREATE INDEX user_tokens_user ON user_tokens(user_id, kind)`}},
}

var systemCleanup = []struct{ what, q string }{
	{"Anmeldedaten gelöschter Nutzer entfernt", `DELETE FROM passkeys WHERE user_id NOT IN (SELECT id FROM users)`},
	{"Sitzungen ohne Nutzer oder Gerät entfernt", `DELETE FROM sessions WHERE user_id NOT IN (SELECT id FROM users)
		OR passkey_id NOT IN (SELECT id FROM passkeys)`},
	{"Einmal-Links gelöschter Nutzer entfernt", `DELETE FROM enroll_tokens WHERE user_id != 0 AND user_id NOT IN (SELECT id FROM users)`},
	{"Zugänge gelöschter Nutzer entfernt", `DELETE FROM user_tokens WHERE user_id NOT IN (SELECT id FROM users)`},
}

// sysForeignKeyStep: Stand 11 (5.0.0) – echte Fremdschlüssel in system.db.
func sysForeignKeyStep(tx *sql.Tx) error {
	for _, c := range systemCleanup {
		res, err := tx.Exec(c.q)
		if err != nil {
			return fmt.Errorf("%s: %w", c.what, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			log.Printf("system.db Schema 11: %s: %d", c.what, n)
		}
	}
	for _, t := range systemFKTables {
		if err := rebuildTable(tx, t, 0); err != nil {
			return fmt.Errorf("%s: %w", t.name, err)
		}
	}
	return nil
}

// rebuildTable baut eine Tabelle in ihre Zielform um (SQLite kann Fremdschlüssel nicht nachträglich anlegen):
// neue Tabelle, Daten kopieren (Leerwerte der Verweise → NULL), alte löschen, umbenennen, Indizes neu. Jede Spalte des
// Bestands muss in der Zielform stehen und jeder Index wieder entstehen – sonst Abbruch statt stillem Verlust. Einzige
// Ausnahme: Spalten früherer Versionen, die kein Code mehr kennt (z. B. jobs.gcal_hash), fallen weg, wenn sie in
// keiner Zeile einen Wert tragen (protokolliert).
func rebuildTable(tx *sql.Tx, t fkTable, uid int64) error {
	oldCols, err := tableColumns(tx, t.name)
	if err != nil {
		return err
	}
	if len(oldCols) == 0 {
		return fmt.Errorf("Tabelle fehlt")
	}
	oldIdx, err := tableIndexes(tx, t.name)
	if err != nil {
		return err
	}
	tmp := t.name + "_fk"
	if _, err := tx.Exec(`CREATE TABLE ` + tmp + ` (` + strings.ReplaceAll(t.body, "{uid}", fmt.Sprint(uid)) + `)`); err != nil {
		return fmt.Errorf("Zielform: %w", err)
	}
	newCols, err := tableColumns(tx, tmp)
	if err != nil {
		return err
	}
	var cols, sel []string
	for _, c := range oldCols {
		if !slices.Contains(newCols, c) {
			var used int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM ` + t.name + ` WHERE ` + c + ` IS NOT NULL AND ` + c + ` != '' AND ` + c + ` != 0`).Scan(&used); err != nil {
				return err
			}
			if used > 0 {
				return fmt.Errorf("Spalte %s fehlt in der Zielform und trägt in %d Zeilen Werte", c, used)
			}
			log.Printf("Schema 11: %s.%s (früherer Stand, überall leer) entfällt", t.name, c)
			continue
		}
		cols = append(cols, c)
		if empty, ok := t.nullable[c]; ok {
			sel = append(sel, `NULLIF(`+c+`, `+empty+`)`)
		} else {
			sel = append(sel, c)
		}
	}
	for c := range t.nullable {
		if !slices.Contains(newCols, c) {
			return fmt.Errorf("Verweisspalte %s fehlt in der Zielform", c)
		}
	}
	stmts := []string{
		`INSERT INTO ` + tmp + ` (` + strings.Join(cols, ", ") + `) SELECT ` + strings.Join(sel, ", ") + ` FROM ` + t.name,
		`DROP TABLE ` + t.name,
		`ALTER TABLE ` + tmp + ` RENAME TO ` + t.name,
	}
	for _, q := range append(stmts, t.indexes...) {
		if _, err := tx.Exec(q); err != nil {
			return fmt.Errorf("%s: %w", q[:min(len(q), 60)], err)
		}
	}
	newIdx, err := tableIndexes(tx, t.name)
	if err != nil {
		return err
	}
	for _, i := range oldIdx {
		if !slices.Contains(newIdx, i) {
			return fmt.Errorf("Index %s fehlt nach dem Umbau", i)
		}
	}
	return nil
}

func tableColumns(tx *sql.Tx, table string) ([]string, error) {
	return queryStrings(tx, `SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
}

// tableIndexes: benannte Indizes einer Tabelle (ohne die automatischen für PRIMARY KEY/UNIQUE).
func tableIndexes(tx *sql.Tx, table string) ([]string, error) {
	return queryStrings(tx, `SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND sql IS NOT NULL ORDER BY name`, table)
}

func queryStrings(tx *sql.Tx, q string, args ...any) ([]string, error) {
	rows, err := tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// fkViolations meldet Verstöße gegen Fremdschlüssel (PRAGMA foreign_key_check); nil = keine.
func fkViolations(q interface {
	Query(string, ...any) (*sql.Rows, error)
}) error {
	rows, err := q.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var found []string
	n := 0
	for rows.Next() {
		var table, parent string
		var rowid sql.NullInt64
		var fkid int
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return err
		}
		if n++; n <= 5 {
			found = append(found, fmt.Sprintf("%s Zeile %d → %s", table, rowid.Int64, parent))
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%d Verweise ins Leere (%s)", n, strings.Join(found, "; "))
	}
	return nil
}

// checkIntegrity prüft beim Öffnen einer daten.db: Fremdschlüssel ohne Verstoß (sonst startet sie nicht) und kein
// sichtbarer Listenpunkt einer Notiz bzw. Planung im Papierkorb (wird nachgezogen und protokolliert).
func checkIntegrity(db *sql.DB, uid int64) error {
	if err := fkViolations(db); err != nil {
		return fmt.Errorf("Fremdschlüssel: %w", err)
	}
	for _, q := range []string{
		`UPDATE list_items SET deleted_at = (SELECT deleted_at FROM jobs WHERE id = list_items.job_id)
			WHERE deleted_at = 0 AND EXISTS (SELECT 1 FROM jobs WHERE id = list_items.job_id AND deleted_at > 0)`,
		`UPDATE list_items SET deleted_at = (SELECT deleted_at FROM plannings WHERE id = list_items.planning_id)
			WHERE deleted_at = 0 AND EXISTS (SELECT 1 FROM plannings WHERE id = list_items.planning_id AND deleted_at > 0)`,
	} {
		res, err := db.Exec(q)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			log.Printf("Prüfung daten.db (Nutzer %d): %d Listenpunkte einer gelöschten Notiz/Planung nachträglich in den Papierkorb", uid, n)
		}
	}
	return nil
}
