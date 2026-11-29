package store

import (
	"database/sql"
	"fmt"
)

// Termine (4.9.0): die Zusatzfelder einer Notiz der Art Termin stehen in appointments, mit Verweis auf ihre Notiz
// (job_id). Job trägt sie weiter als Felder (TerminAt …); gelesen über apptCols, geschrieben über saveAppointment.

// apptCols: Termin-Felder einer Notiz in der Reihenfolge von scanJob (0 = kein Termin).
const apptCols = `COALESCE((SELECT a.starts_at FROM appointments a WHERE a.job_id = id), 0) AS termin_at,
 COALESCE((SELECT a.all_day FROM appointments a WHERE a.job_id = id), 0) AS termin_ganztag,
 COALESCE((SELECT a.remind_at FROM appointments a WHERE a.job_id = id), 0) AS erinnerung_at,
 COALESCE((SELECT a.reminded_at FROM appointments a WHERE a.job_id = id), 0) AS erinnert_at`

// apptJobs: Notizen mit Termin (für WHERE … id IN / NOT IN).
const apptJobs = `(SELECT job_id FROM appointments)`

// appointmentsStep: Stand 7 (4.9.0) – Termine in eigene Tabelle; die Termin-Spalten verlassen jobs.
func appointmentsStep(tx *sql.Tx, uid int64) error {
	if _, err := tx.Exec(fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS appointments (
  job_id TEXT PRIMARY KEY,
  starts_at INTEGER NOT NULL,
  all_day INTEGER NOT NULL DEFAULT 0,
  remind_at INTEGER NOT NULL DEFAULT 0,
  reminded_at INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT %d
);
CREATE INDEX IF NOT EXISTS appointments_start ON appointments(starts_at);
CREATE INDEX IF NOT EXISTS appointments_remind ON appointments(remind_at) WHERE remind_at > 0 AND reminded_at = 0;`, uid)); err != nil {
		return err
	}
	var n int
	tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('jobs') WHERE name = 'termin_at'`).Scan(&n)
	if n == 0 {
		return nil
	}
	for _, q := range []string{
		`INSERT OR IGNORE INTO appointments (job_id, starts_at, all_day, remind_at, reminded_at)
			SELECT id, termin_at, termin_ganztag, erinnerung_at, erinnert_at FROM jobs WHERE termin_at > 0`,
		`DROP INDEX IF EXISTS jobs_termin`,
		`DROP INDEX IF EXISTS jobs_verlauf`,
		`ALTER TABLE jobs DROP COLUMN termin_at`,
		`ALTER TABLE jobs DROP COLUMN termin_ganztag`,
		`ALTER TABLE jobs DROP COLUMN erinnerung_at`,
		`ALTER TABLE jobs DROP COLUMN erinnert_at`,
		`ALTER TABLE jobs DROP COLUMN termin_ok_at`,
		`CREATE INDEX IF NOT EXISTS jobs_verlauf ON jobs(planning_id, deleted_at, received_at, mode, erledigt_at, read_at, empty)`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return fmt.Errorf("%s: %w", q[:min(len(q), 40)], err)
		}
	}
	return nil
}

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

// saveAppointment schreibt den Termin einer Notiz (TerminAt = 0: keiner). Die gesendete Erinnerung nur bei
// FlagsChanged (sonst überschriebe ein Worker mit altem Stand eine inzwischen gesendete).
func saveAppointment(ex execer, j *Job) error {
	if j.TerminAt <= 0 {
		_, err := ex.Exec(`DELETE FROM appointments WHERE job_id = ?`, j.ID)
		return err
	}
	_, err := ex.Exec(`INSERT INTO appointments (job_id, starts_at, all_day, remind_at, reminded_at) VALUES (?,?,?,?,?)
		ON CONFLICT(job_id) DO UPDATE SET starts_at = excluded.starts_at, all_day = excluded.all_day, remind_at = excluded.remind_at,
		reminded_at = CASE WHEN ? THEN excluded.reminded_at ELSE reminded_at END`,
		j.ID, j.TerminAt, j.TerminAllDay, j.RemindAt, j.RemindedAt, j.FlagsChanged)
	return err
}

// jobArtStep: Stand 8 (4.9.0) – feste Art je Notiz (notiz | termin | sendung | planung) statt Nachschauen in den
// Zusatztabellen; Verlauf und Zähler lesen sie aus dem Index.
func jobArtStep(tx *sql.Tx, _ int64) error {
	var n int
	tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('jobs') WHERE name = 'art'`).Scan(&n)
	if n == 0 {
		if _, err := tx.Exec(`ALTER TABLE jobs ADD COLUMN art TEXT NOT NULL DEFAULT 'notiz'`); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`UPDATE jobs SET art = ` + artExpr,
		`DROP INDEX IF EXISTS jobs_verlauf`,
		`CREATE INDEX IF NOT EXISTS jobs_verlauf ON jobs(planning_id, deleted_at, received_at, art, mode, erledigt_at, read_at, empty)`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// artExpr: Art einer Notiz aus Eingabeweg und Zusatztabellen (Aktion = Notiz mit Agent-Auftrag). Sendung vor Termin (eine Paketmail mit Liefertag
// bleibt eine Sendung).
const artExpr = `CASE WHEN mode = 'planung' THEN 'planung'
	WHEN EXISTS (SELECT 1 FROM agent_tasks t WHERE t.job_id = jobs.id) THEN 'aktion'
	WHEN EXISTS (SELECT 1 FROM shipments s WHERE s.job_id = jobs.id) THEN 'sendung'
	WHEN EXISTS (SELECT 1 FROM appointments a WHERE a.job_id = jobs.id) THEN 'termin'
	ELSE 'notiz' END`

// syncArt setzt jobs.art neu; nach jeder Änderung an mode, Termin oder Sendungen einer Notiz.
func syncArt(ex execer, jobID string) error {
	if jobID == "" {
		return nil
	}
	_, err := ex.Exec(`UPDATE jobs SET art = `+artExpr+` WHERE id = ?`, jobID)
	return err
}

// historyIndexStep: Stand 9 (4.9.0) – der Verlauf-Index deckt alle Bedingungen ab (auch parent_id und art), damit
// Verlauf, Zähler und Nachbarn nur den Index lesen statt der breiten Zeilen.
func historyIndexStep(tx *sql.Tx, _ int64) error {
	_, err := tx.Exec(`DROP INDEX IF EXISTS jobs_verlauf;
CREATE INDEX jobs_verlauf ON jobs(planning_id, parent_id, deleted_at, received_at, art, mode, erledigt_at, read_at, empty)`)
	return err
}
