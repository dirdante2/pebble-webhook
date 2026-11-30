package store

// DeleteAgentLog löscht das Ausführungsprotokoll (Schritte, Ausgaben, Freigaben) beendeter Aufträge einer Notiz.
// Die Auftragszeile bleibt: an ihr hängt die Art Aktion der Notiz (Papierkorb, Wiederherstellen).
func (s *Store) DeleteAgentLog(jobID string) (int64, error) {
	res, err := s.DB.Exec(`DELETE FROM agent_events WHERE task_id IN (SELECT id FROM agent_tasks
 WHERE job_id = ? AND state IN ('fertig', 'fehler', 'abgebrochen'))`, jobID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
