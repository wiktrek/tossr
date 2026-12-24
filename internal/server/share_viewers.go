package server

// Resolve current account names without changing the saved recipient list.
// Direct grants take precedence over team membership.
func (a *App) shareViewers(s *Share) error {
	if len(s.accounts) == 0 {
		return nil
	}
	rows, err := a.db.Query(`SELECT DISTINCT u.username FROM shares s,json_each(s.recipients) r
 LEFT JOIN team_users t ON '@'||t.team=r.key
 JOIN users u ON u.id=coalesce(t.user_id,r.key)
 WHERE s.id=? AND u.disabled=0 AND u.id<>s.user_id
 AND (t.user_id IS NULL OR NOT EXISTS (SELECT 1 FROM json_each(s.recipients) direct WHERE direct.key=u.id))
 AND coalesce((SELECT json_extract(g.value,'$.view') FROM json_each(s.rights) g WHERE g.key=r.value),1)
 ORDER BY u.username`, s.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		s.Viewers = append(s.Viewers, name)
	}
	return rows.Err()
}
