package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Agent-Aufträge (4.10.0): Freitext-Aufträge an einen KI-Agenten, der auf einem Server des Nutzers läuft und sich
// ausgehend verbindet. Jeder Auftrag sammelt seine Ereignisse (Text, Werkzeug, Freigabe …) in agent_events.
// Die Tabellen kommen ohne neuen Schema-Stand dazu (nur Anlegen): ältere Versionen stört das nicht.

// Stände eines Agent-Auftrags.
const (
	AgentWaiting  = "wartet"      // angelegt, noch nicht vom Agenten angenommen
	AgentRunning  = "laeuft"      // Agent arbeitet
	AgentApproval = "freigabe"    // Agent wartet auf eine Freigabe
	AgentDone     = "fertig"      // erfolgreich beendet
	AgentFailed   = "fehler"      // abgebrochen mit Fehler
	AgentCanceled = "abgebrochen" // vom Nutzer abgebrochen
)

// AgentFinal: Stand, der sich nicht mehr ändert.
func AgentFinal(state string) bool {
	return state == AgentDone || state == AgentFailed || state == AgentCanceled
}

// Entscheidungen einer Freigabe.
const (
	AgentAllowed = "erlaubt"
	AgentDenied  = "abgelehnt"
)

const agentSchema = `
CREATE TABLE IF NOT EXISTS agent_tasks (
  id TEXT PRIMARY KEY,
  job_id TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'wartet',
  result TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  cost REAL NOT NULL DEFAULT 0,
  cancel_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT %[1]d
);
CREATE INDEX IF NOT EXISTS agent_tasks_created ON agent_tasks(created_at);
CREATE TABLE IF NOT EXISTS agent_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  approval_id TEXT NOT NULL DEFAULT '',
  decision TEXT NOT NULL DEFAULT '',
  decided_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  user_id INTEGER NOT NULL DEFAULT %[1]d
);
CREATE INDEX IF NOT EXISTS agent_events_task ON agent_events(task_id, id);
CREATE INDEX IF NOT EXISTS agent_events_approval ON agent_events(approval_id);`

func addAgentTables(db *sql.DB, uid int64) error {
	if _, err := db.Exec(fmt.Sprintf(agentSchema, uid)); err != nil {
		return err
	}
	// Aufträge vor 4.10.0.x hatten keine Notiz (job_id).
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('agent_tasks') WHERE name = 'job_id'`).Scan(&n)
	if n == 0 {
		if _, err := db.Exec(`ALTER TABLE agent_tasks ADD COLUMN job_id TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	// Verständliche Erklärung einer Freigabe (ab 5.0.0).
	n = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('agent_events') WHERE name = 'explanation'`).Scan(&n)
	if n == 0 {
		if _, err := db.Exec(`ALTER TABLE agent_events ADD COLUMN explanation TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	_, err := db.Exec(`CREATE INDEX IF NOT EXISTS agent_tasks_job ON agent_tasks(job_id)`)
	return err
}

type AgentTask struct {
	ID         string
	JobID      string // Notiz der Art Aktion, aus der der Auftrag kommt
	Text       string
	State      string
	Result     string
	Error      string
	Cost       float64
	CancelAt   int64 // Abbruch angefordert seit; 0 = nein
	CreatedAt  int64
	StartedAt  int64
	FinishedAt int64
}

type AgentEvent struct {
	ID         int64
	TaskID     string
	Kind       string // start | text | werkzeug | freigabe | ende | fehler | abbruch
	Body       string
	ApprovalID string // nur bei kind freigabe
	// Explanation: verständlicher Satz zur Freigabe (Kurztitel-Modell); leer = keine erzeugt
	Explanation string
	Decision    string // '' = offen | erlaubt | abgelehnt
	DecidedAt   int64
	CreatedAt   int64
}

const agentTaskCols = `id, COALESCE(job_id, ''), text, state, result, error, cost, cancel_at, created_at, started_at, finished_at`

func scanAgentTask(sc interface{ Scan(...any) error }) (*AgentTask, error) {
	t := &AgentTask{}
	err := sc.Scan(&t.ID, &t.JobID, &t.Text, &t.State, &t.Result, &t.Error, &t.Cost, &t.CancelAt, &t.CreatedAt, &t.StartedAt, &t.FinishedAt)
	return t, err
}

const agentEventCols = `id, task_id, kind, body, approval_id, explanation, decision, decided_at, created_at`

func scanAgentEvent(sc interface{ Scan(...any) error }) (*AgentEvent, error) {
	e := &AgentEvent{}
	err := sc.Scan(&e.ID, &e.TaskID, &e.Kind, &e.Body, &e.ApprovalID, &e.Explanation, &e.Decision, &e.DecidedAt, &e.CreatedAt)
	return e, err
}

// InsertAgentTask legt einen Auftrag an; mit Notiz wird diese zur Art Aktion.
func (s *Store) InsertAgentTask(t *AgentTask) error {
	if _, err := s.DB.Exec(`INSERT INTO agent_tasks (id, job_id, text, state, created_at) VALUES (?, ?, ?, ?, ?)`,
		t.ID, Ref(t.JobID), t.Text, t.State, t.CreatedAt); err != nil {
		return err
	}
	return syncArt(s.DB, t.JobID)
}

// AgentTaskByJob: neuester Auftrag einer Notiz.
func (s *Store) AgentTaskByJob(jobID string) (*AgentTask, error) {
	return scanAgentTask(s.DB.QueryRow(`SELECT `+agentTaskCols+` FROM agent_tasks WHERE job_id = ? ORDER BY created_at DESC LIMIT 1`, jobID))
}

func (s *Store) AgentTask(id string) (*AgentTask, error) {
	return scanAgentTask(s.DB.QueryRow(`SELECT `+agentTaskCols+` FROM agent_tasks WHERE id = ?`, id))
}

// AgentTasks: Aufträge seit since, neueste zuerst.
func (s *Store) AgentTasks(since int64, limit int) ([]*AgentTask, error) {
	return s.agentTasksWhere(`created_at >= ? ORDER BY created_at DESC LIMIT ?`, since, limit)
}

// PruneAgent löscht Protokolle beendeter Aufträge, die vor before endeten, und Aufträge ohne Notiz (nie eine gehabt
// oder endgültig gelöscht: der Fremdschlüssel setzt job_id dann auf NULL). Aufträge einer Notiz bleiben als Zeile (Auftrag, Ergebnis): an ihnen hängt die Art Aktion der Notiz.
func (s *Store) PruneAgent(before int64) (events, tasks int64, err error) {
	res, err := s.DB.Exec(`DELETE FROM agent_events WHERE task_id IN (SELECT id FROM agent_tasks
 WHERE state IN ('fertig', 'fehler', 'abgebrochen') AND finished_at > 0 AND finished_at < ?)`, before)
	if err != nil {
		return 0, 0, err
	}
	events, _ = res.RowsAffected()
	res, err = s.DB.Exec(`DELETE FROM agent_tasks WHERE state IN ('fertig', 'fehler', 'abgebrochen') AND finished_at > 0
 AND finished_at < ? AND job_id IS NULL`, before)
	if err != nil {
		return events, 0, err
	}
	tasks, _ = res.RowsAffected()
	return events, tasks, nil
}

// AgentOpenTasks: alle noch nicht beendeten Aufträge, älteste zuerst (für den Agenten nach dem Verbinden).
func (s *Store) AgentOpenTasks() ([]*AgentTask, error) {
	return s.agentTasksWhere(`state NOT IN (?, ?, ?) ORDER BY created_at`, AgentDone, AgentFailed, AgentCanceled)
}

func (s *Store) agentTasksWhere(where string, args ...any) ([]*AgentTask, error) {
	rows, err := s.DB.Query(`SELECT `+agentTaskCols+` FROM agent_tasks WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*AgentTask
	for rows.Next() {
		t, err := scanAgentTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetAgentState setzt den Stand eines offenen Auftrags; ein beendeter bleibt, wie er ist (false).
func (s *Store) SetAgentState(id, state string) (bool, error) {
	now := Now()
	q := `UPDATE agent_tasks SET state = ?,
  started_at = CASE WHEN started_at = 0 AND ? IN ('laeuft', 'freigabe') THEN ? ELSE started_at END
 WHERE id = ? AND state NOT IN ('fertig', 'fehler', 'abgebrochen')`
	res, err := s.DB.Exec(q, state, state, now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// FinishAgentTask beendet einen offenen Auftrag mit Ergebnis oder Fehler.
func (s *Store) FinishAgentTask(id, state, result, errText string, cost float64) (bool, error) {
	if !AgentFinal(state) {
		return false, errors.New("kein Endstand")
	}
	res, err := s.DB.Exec(`UPDATE agent_tasks SET state = ?, result = ?, error = ?, cost = ?, finished_at = ?
 WHERE id = ? AND state NOT IN ('fertig', 'fehler', 'abgebrochen')`, state, result, errText, cost, Now(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RequestAgentCancel vermerkt den Abbruchwunsch; ein noch nicht angenommener Auftrag endet sofort.
func (s *Store) RequestAgentCancel(id string) error {
	now := Now()
	if _, err := s.DB.Exec(`UPDATE agent_tasks SET cancel_at = ? WHERE id = ? AND cancel_at = 0`, now, id); err != nil {
		return err
	}
	_, err := s.DB.Exec(`UPDATE agent_tasks SET state = 'abgebrochen', finished_at = ? WHERE id = ? AND state = 'wartet'`, now, id)
	return err
}

func (s *Store) AddAgentEvent(e *AgentEvent) error {
	if e.CreatedAt == 0 {
		e.CreatedAt = Now()
	}
	res, err := s.DB.Exec(`INSERT INTO agent_events (task_id, kind, body, approval_id, explanation, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		e.TaskID, e.Kind, e.Body, e.ApprovalID, e.Explanation, e.CreatedAt)
	if err != nil {
		return err
	}
	e.ID, err = res.LastInsertId()
	return err
}

// AgentEvents: Ereignisse eines Auftrags nach id > after, in Reihenfolge.
func (s *Store) AgentEvents(taskID string, after int64) ([]*AgentEvent, error) {
	rows, err := s.DB.Query(`SELECT `+agentEventCols+` FROM agent_events WHERE task_id = ? AND id > ? ORDER BY id`, taskID, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*AgentEvent
	for rows.Next() {
		e, err := scanAgentEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AgentApproval liefert die Freigabe-Anfrage zu einer Kennung.
func (s *Store) AgentApproval(approvalID string) (*AgentEvent, error) {
	return scanAgentEvent(s.DB.QueryRow(`SELECT `+agentEventCols+` FROM agent_events WHERE approval_id = ? AND kind = 'freigabe'`, approvalID))
}

// SetAgentExplanation trägt die verständliche Erklärung einer Freigabe nach.
func (s *Store) SetAgentExplanation(approvalID, text string) error {
	_, err := s.DB.Exec(`UPDATE agent_events SET explanation = ? WHERE approval_id = ? AND kind = 'freigabe'`, text, approvalID)
	return err
}

// DecideAgentApproval entscheidet eine offene Freigabe genau einmal (false = schon entschieden oder unbekannt).
func (s *Store) DecideAgentApproval(approvalID, decision string) (bool, error) {
	if decision != AgentAllowed && decision != AgentDenied {
		return false, errors.New("unbekannte Entscheidung")
	}
	res, err := s.DB.Exec(`UPDATE agent_events SET decision = ?, decided_at = ? WHERE approval_id = ? AND kind = 'freigabe' AND decision = ''`,
		decision, Now(), approvalID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// AgentOpenApprovals: Zahl offener Freigaben (für den Menüzähler).
func (s *Store) AgentOpenApprovals() (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM agent_events e JOIN agent_tasks t ON t.id = e.task_id
 WHERE e.kind = 'freigabe' AND e.decision = '' AND t.state = 'freigabe'`).Scan(&n)
	return n, err
}
