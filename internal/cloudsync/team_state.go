package cloudsync

import (
	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// teamLog returns the records of a team's log this computer has checked.
func (s *State) teamLog(teamID string) ([]e2e.SignedRecord, error) {
	rows, err := s.db.Query(`SELECT body, sig FROM team_log WHERE team_id = ? ORDER BY seq`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []e2e.SignedRecord
	for rows.Next() {
		var r e2e.SignedRecord
		if err := rows.Scan(&r.Body, &r.Sig); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// addTeamLog stores checked records that follow record number `after`.
func (s *State) addTeamLog(teamID string, after uint64, records []e2e.SignedRecord) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, r := range records {
		if _, err := tx.Exec(`INSERT INTO team_log (team_id, seq, body, sig) VALUES (?, ?, ?, ?)`, teamID, after+uint64(i)+1, r.Body, r.Sig); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// logTeams lists the teams with a stored log.
func (s *State) logTeams() ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT team_id FROM team_log`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *State) dropTeamLog(teamID string) error {
	_, err := s.db.Exec(`DELETE FROM team_log WHERE team_id = ?1; DELETE FROM people WHERE team_id = ?1;
		DELETE FROM meta WHERE key = 'offer:' || ?1`, teamID)
	return err
}

// dropVault forgets everything about a vault that isn't on this computer anymore.
func (s *State) dropVault(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`DELETE FROM links WHERE vault_id = ?`, `DELETE FROM waiting WHERE vault_id = ?`, `DELETE FROM remote WHERE vault_id = ?`,
		`DELETE FROM activity WHERE vault_id = ?`, `DELETE FROM activity_queue WHERE vault_id = ?`,
		`DELETE FROM meta WHERE key IN ('cursor:' || ?1, 'head:' || ?1, 'remote:' || ?1, 'readonly:' || ?1)`,
	} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// refetch makes the next pull apply every item again, over whatever is linked here.
func (s *State) refetch(vaultID string) error {
	if _, err := s.db.Exec(`UPDATE links SET version = 0 WHERE vault_id = ?`, vaultID); err != nil {
		return err
	}
	return s.setCursor(vaultID, 0)
}
