package hosts

import (
	"database/sql"
	"errors"
)

// ErrOtherTeam means a vault id is already in use by another team on this computer.
var ErrOtherTeam = errors.New("the vault belongs to another team")

// VaultInfo is a team vault on this computer.
type VaultInfo struct {
	ID       string `json:"id"`
	TeamID   string `json:"teamId"`
	TeamName string `json:"teamName"`
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
}

// Vaults lists the team vaults this computer has.
func (s *TeamStore) Vaults() ([]VaultInfo, error) {
	rows, err := s.db.Query(`SELECT id, team_id, team_name, name, read_only FROM vaults ORDER BY team_name COLLATE NOCASE, team_id, name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VaultInfo{}
	for rows.Next() {
		var v VaultInfo
		if err := rows.Scan(&v.ID, &v.TeamID, &v.TeamName, &v.Name, &v.ReadOnly); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SaveVault adds a team vault or updates its name and access. It says whether anything changed.
func (s *TeamStore) SaveVault(v VaultInfo) (bool, error) {
	if v.ID == "" || v.TeamID == "" {
		return false, errNoVault
	}
	res, err := s.db.Exec(`INSERT INTO vaults (id, team_id, team_name, name, read_only) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET team_name = excluded.team_name, name = excluded.name, read_only = excluded.read_only
		WHERE team_id = excluded.team_id AND (team_name, name, read_only) <> (excluded.team_name, excluded.name, excluded.read_only)`,
		v.ID, v.TeamID, v.TeamName, v.Name, v.ReadOnly)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n > 0 {
		return n > 0, err
	}
	var team string
	if err := s.db.QueryRow(`SELECT team_id FROM vaults WHERE id = ?`, v.ID).Scan(&team); err != nil {
		return false, err
	}
	if team != v.TeamID {
		return false, ErrOtherTeam
	}
	return false, nil
}

// SetAuthor records who made the shared part of a host as it is now. The first one is who shared it.
func (s *TeamStore) SetAuthor(vaultID string, id int64, account string) error {
	_, err := s.db.Exec(`UPDATE hosts SET changed_by = ?1, added_by = CASE added_by WHEN '' THEN ?1 ELSE added_by END WHERE id = ?2 AND vault_id = ?3`, account, id, vaultID)
	return err
}

// DeleteAll removes every team vault from this computer, with the member's own settings for them (after signing out).
func (s *TeamStore) DeleteAll() error {
	vaults, err := s.vaultIDs()
	if err != nil {
		return err
	}
	for _, id := range vaults {
		if err := s.DeleteVault(id); err != nil {
			return err
		}
	}
	_, err = s.db.Exec(`DELETE FROM joins`)
	return err
}

func (s *TeamStore) vaultIDs() ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM vaults UNION SELECT vault_id FROM hosts UNION SELECT vault_id FROM snippets`)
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

// Join is a team this account made or asked to join.
type Join struct {
	ID     int64
	TeamID string
	Proof  string
}

// Joins lists them, the newest last.
func (s *TeamStore) Joins() ([]Join, error) {
	rows, err := s.db.Query(`SELECT id, team_id, proof FROM joins ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Join
	for rows.Next() {
		var j Join
		if err := rows.Scan(&j.ID, &j.TeamID, &j.Proof); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// SaveJoin adds one (id 0) or replaces it. The same proof isn't added twice.
func (s *TeamStore) SaveJoin(id int64, teamID, proof string) (int64, error) {
	if id == 0 {
		err := s.db.QueryRow(`SELECT id FROM joins WHERE team_id = ? AND proof = ?`, teamID, proof).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
		id = 0
	}
	return s.write(id, `INSERT INTO joins (team_id, proof) VALUES (?, ?)`, `UPDATE joins SET team_id = ?, proof = ? WHERE id = ?`, teamID, proof)
}

// DeleteJoin removes one.
func (s *TeamStore) DeleteJoin(id int64) error { return s.remove(`DELETE FROM joins WHERE id = ?`, id) }
