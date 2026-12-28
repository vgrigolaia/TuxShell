package hosts

import (
	"database/sql"
	"errors"
	"strings"
)

// Snippets returns the snippets of a team vault by group, then name.
func (s *TeamStore) Snippets(vaultID string) ([]Snippet, error) {
	rows, err := s.db.Query(`SELECT id, name, command, grp FROM snippets WHERE vault_id = ? ORDER BY grp = '', grp COLLATE NOCASE, name`, vaultID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Snippet{}
	for rows.Next() {
		var sn Snippet
		if err := rows.Scan(&sn.ID, &sn.Name, &sn.Command, &sn.Group); err != nil {
			return nil, err
		}
		list = append(list, sn)
	}
	return list, rows.Err()
}

// SaveSnippet inserts (ID 0) or updates a snippet of a team vault.
func (s *TeamStore) SaveSnippet(vaultID string, sn Snippet) (Snippet, error) {
	if vaultID == "" {
		return sn, errNoVault
	}
	sn.normalize()
	if err := sn.validate(); err != nil {
		return sn, err
	}
	id, err := s.write(sn.ID, `INSERT INTO snippets (name, command, grp, vault_id) VALUES (?, ?, ?, ?)`,
		`UPDATE snippets SET name = ?, command = ?, grp = ? WHERE vault_id = ? AND id = ?`, sn.Name, sn.Command, sn.Group, vaultID)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: snippets.vault_id, snippets.name") {
		err = &ValidationError{Field: "name", Message: "A snippet with this name already exists"}
	}
	sn.ID = id
	return sn, err
}

// DeleteSnippet removes a snippet of a team vault.
func (s *TeamStore) DeleteSnippet(vaultID string, id int64) error {
	return s.remove(`DELETE FROM snippets WHERE id = ? AND vault_id = ?`, id, vaultID)
}

// Tunnels returns the tunnels of a team vault, or of all when vaultID is "".
func (s *TeamStore) Tunnels(vaultID string) ([]Tunnel, error) {
	rows, err := s.db.Query(`SELECT id, name, host_id, kind, bind_port, target_host, target_port FROM tunnels WHERE ?1 = '' OR vault_id = ?1 ORDER BY bind_port, id`, vaultID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Tunnel{}
	for rows.Next() {
		var t Tunnel
		if err := rows.Scan(&t.ID, &t.Name, &t.HostID, &t.Kind, &t.BindPort, &t.TargetHost, &t.TargetPort); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

// SaveTunnel inserts (ID 0) or updates a tunnel of a team vault. Its host must be in the same vault.
func (s *TeamStore) SaveTunnel(vaultID string, t Tunnel) (Tunnel, error) {
	if vaultID == "" {
		return t, errNoVault
	}
	t.normalize()
	if err := t.validate(); err != nil {
		return t, err
	}
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM hosts WHERE id = ? AND vault_id = ?`, t.HostID, vaultID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return t, &ValidationError{Field: "hostId", Message: "That host no longer exists"}
	}
	if err != nil {
		return t, err
	}
	t.ID, err = s.write(t.ID, `INSERT INTO tunnels (name, host_id, kind, bind_port, target_host, target_port, vault_id) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		`UPDATE tunnels SET name = ?, host_id = ?, kind = ?, bind_port = ?, target_host = ?, target_port = ? WHERE vault_id = ? AND id = ?`,
		t.Name, t.HostID, t.Kind, t.BindPort, t.TargetHost, t.TargetPort, vaultID)
	return t, err
}

// DeleteTunnel removes a tunnel of a team vault.
func (s *TeamStore) DeleteTunnel(vaultID string, id int64) error {
	return s.remove(`DELETE FROM tunnels WHERE id = ? AND vault_id = ?`, id, vaultID)
}

// write runs insert (id 0) or update, which takes the id as its last argument, and returns the row's id.
func (s *TeamStore) write(id int64, insert, update string, args ...any) (int64, error) {
	if id == 0 {
		res, err := s.db.Exec(insert, args...)
		if err != nil {
			return 0, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return 0, err
		}
	} else {
		res, err := s.db.Exec(update, append(args, id)...)
		if err != nil {
			return id, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return id, ErrNotFound
		}
	}
	s.changed()
	return id, nil
}

func (s *TeamStore) remove(query string, args ...any) error {
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.changed()
	return nil
}
