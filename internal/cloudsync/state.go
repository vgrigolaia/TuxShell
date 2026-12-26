package cloudsync

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	_ "modernc.org/sqlite"
)

// State is the local bookkeeping in sync.db: which local record is which remote item, at which version, and what it
// looked like when last synced (a hash, to tell local edits apart). No host data is stored here.
type State struct{ db *sql.DB }

// mapping links one local record to one remote item.
type mapping struct {
	ItemID  string
	Kind    string
	LocalID int64
	Version uint64
	Hash    string // SHA-256 of the record's payload when last synced
}

// OpenState opens (creating if needed) sync.db at path with 0600 permissions.
func OpenState(path string) (*State, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS items (
			item_id  TEXT PRIMARY KEY,
			kind     TEXT NOT NULL,
			local_id INTEGER NOT NULL,
			version  INTEGER NOT NULL,
			hash     TEXT NOT NULL,
			UNIQUE (kind, local_id)
		);
		-- Remote items that couldn't be stored here yet (a tunnel whose host isn't here, a kind from a newer
		-- TuxShell, settings that couldn't be read), kept as they came (still encrypted) and tried again each sync.
		CREATE TABLE IF NOT EXISTS pending (item_id TEXT PRIMARY KEY, item TEXT NOT NULL);
		-- Every item the server holds for a vault, as served (tombstones too), to check its signed head.
		CREATE TABLE IF NOT EXISTS remote (
			vault_id  TEXT NOT NULL,
			item_id   TEXT NOT NULL,
			version   INTEGER NOT NULL,
			key_gen   INTEGER NOT NULL,
			data_hash BLOB NOT NULL,
			PRIMARY KEY (vault_id, item_id)
		);`)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &State{db: db}, nil
}

// Close closes sync.db.
func (s *State) Close() error { return s.db.Close() }

func (s *State) cursor(vaultID string) (int64, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, "cursor:"+vaultID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

func (s *State) setCursor(vaultID string, c int64) error {
	_, err := s.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		"cursor:"+vaultID, strconv.FormatInt(c, 10))
	return err
}

func (s *State) byItem(itemID string) (mapping, bool, error) {
	m := mapping{ItemID: itemID}
	err := s.db.QueryRow(`SELECT kind, local_id, version, hash FROM items WHERE item_id = ?`, itemID).
		Scan(&m.Kind, &m.LocalID, &m.Version, &m.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	return m, err == nil, err
}

// pinVault remembers the personal vault and the highest key generation seen for an account, and refuses another
// vault or an older generation later (a server swapping in an old or different, still validly signed, vault).
func (s *State) pinVault(accountID, vaultID string, gen uint64) error {
	key := "vault:" + accountID
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		id, g, _ := strings.Cut(v, " ")
		old, _ := strconv.ParseUint(g, 10, 64)
		if id != vaultID || gen < old {
			return fmt.Errorf("%w: the personal vault changed", ErrServerData)
		}
		if gen == old {
			return nil
		}
	}
	_, err = s.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		key, vaultID+" "+strconv.FormatUint(gen, 10))
	return err
}

// itemOf returns the item linked to a local record.
func (s *State) itemOf(kind string, localID int64) (string, bool) {
	var id string
	err := s.db.QueryRow(`SELECT item_id FROM items WHERE kind = ? AND local_id = ? ORDER BY version DESC LIMIT 1`, kind, localID).Scan(&id)
	return id, err == nil
}

// localOf returns the local record linked to an item of kind.
func (s *State) localOf(kind, itemID string) (int64, bool) {
	var id int64
	err := s.db.QueryRow(`SELECT local_id FROM items WHERE kind = ? AND item_id = ?`, kind, itemID).Scan(&id)
	return id, err == nil
}

func (s *State) all(kind string) ([]mapping, error) {
	rows, err := s.db.Query(`SELECT item_id, local_id, version, hash FROM items WHERE kind = ?`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mapping
	for rows.Next() {
		m := mapping{Kind: kind}
		if err := rows.Scan(&m.ItemID, &m.LocalID, &m.Version, &m.Hash); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *State) put(m mapping) error {
	_, err := s.db.Exec(`INSERT INTO items (item_id, kind, local_id, version, hash) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (item_id) DO UPDATE SET kind = excluded.kind, local_id = excluded.local_id,
		version = excluded.version, hash = excluded.hash`, m.ItemID, m.Kind, m.LocalID, m.Version, m.Hash)
	return err
}

func (s *State) remove(itemID string) error {
	_, err := s.db.Exec(`DELETE FROM items WHERE item_id = ?`, itemID)
	return err
}

func (s *State) pendingItems() ([]RemoteItem, error) {
	rows, err := s.db.Query(`SELECT item FROM pending`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RemoteItem
	for rows.Next() {
		var raw string
		var it RemoteItem
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(raw), &it) == nil {
			out = append(out, it)
		}
	}
	return out, rows.Err()
}

func (s *State) setPending(it RemoteItem) error {
	raw, err := json.Marshal(it)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO pending (item_id, item) VALUES (?, ?) ON CONFLICT (item_id) DO UPDATE SET item = excluded.item`,
		it.ID, string(raw))
	return err
}

func (s *State) dropPending(itemID string) error {
	_, err := s.db.Exec(`DELETE FROM pending WHERE item_id = ?`, itemID)
	return err
}

// forgetMissing drops the links of kind whose local record is gone, so the next full pull brings those records back.
func (s *State) forgetMissing(kind string, present map[int64]bool) error {
	maps, err := s.all(kind)
	if err != nil {
		return err
	}
	for _, m := range maps {
		if !present[m.LocalID] {
			if err := s.remove(m.ItemID); err != nil {
				return err
			}
		}
	}
	return nil
}

// Reset forgets everything (after signing out), so the next sign-in starts clean.
func (s *State) Reset() error {
	_, err := s.db.Exec(`DELETE FROM items; DELETE FROM meta; DELETE FROM pending; DELETE FROM remote;`)
	return err
}

func (s *State) metaUint(key string) (uint64, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(v, 10, 64)
}

func (s *State) setMetaUint(key string, n uint64) error {
	_, err := s.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		key, strconv.FormatUint(n, 10))
	return err
}

// headSeq is the highest signed head seq seen for a vault (0: none yet).
func (s *State) headSeq(vaultID string) (uint64, error) { return s.metaUint("head:" + vaultID) }

func (s *State) setHeadSeq(vaultID string, seq uint64) error {
	return s.setMetaUint("head:"+vaultID, seq)
}

// remoteReady reports whether the remote table holds the whole vault (it was filled by a pull from the start).
// Computers that synced before heads existed pull once from the start to fill it.
func (s *State) remoteReady(vaultID string) (bool, error) {
	n, err := s.metaUint("remote:" + vaultID)
	return n == 1, err
}

func (s *State) setRemoteReady(vaultID string) error { return s.setMetaUint("remote:"+vaultID, 1) }

// putRemote records an item as the server holds it, unless a newer version is already recorded.
func (s *State) putRemote(vaultID string, e e2e.HeadEntry) error {
	_, err := s.db.Exec(`INSERT INTO remote (vault_id, item_id, version, key_gen, data_hash) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (vault_id, item_id) DO UPDATE SET version = excluded.version, key_gen = excluded.key_gen,
		data_hash = excluded.data_hash WHERE excluded.version >= remote.version`,
		vaultID, e.ID, e.Version, e.KeyGen, e.DataHash[:])
	return err
}

// remoteDigest is the head digest of everything recorded for the vault.
func (s *State) remoteDigest(vaultID string) ([32]byte, error) {
	rows, err := s.db.Query(`SELECT item_id, version, key_gen, data_hash FROM remote WHERE vault_id = ?`, vaultID)
	if err != nil {
		return [32]byte{}, err
	}
	defer rows.Close()
	var list []e2e.HeadEntry
	for rows.Next() {
		var e e2e.HeadEntry
		var h []byte
		if err := rows.Scan(&e.ID, &e.Version, &e.KeyGen, &h); err != nil {
			return [32]byte{}, err
		}
		copy(e.DataHash[:], h)
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return [32]byte{}, err
	}
	return e2e.HeadDigest(list), nil
}
