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
// looked like when last synced (a hash, to tell local edits apart). Of team vaults it also holds the records as last
// synced (they are in teams.db anyway) and the activity. No other host data is stored here.
type State struct{ db *sql.DB }

// mapping links one local record to one remote item.
type mapping struct {
	ItemID  string
	Kind    string
	LocalID int64
	Version uint64
	Hash    string // SHA-256 of the record's payload when last synced
	Data    []byte // that payload, only in team vaults: the activity says what changed. nil if it isn't known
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
	// Each change waits for the disk once instead of several times. It stays on in the file; without it (another TuxShell
	// has the file open right now) everything works, only slower.
	_, _ = db.Exec(`PRAGMA journal_mode = WAL`)
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		-- Which local record is which item, per vault: the server picks what it serves, so an item id from one vault
		-- must never lead to a record of another.
		CREATE TABLE IF NOT EXISTS links (
			vault_id TEXT NOT NULL,
			item_id  TEXT NOT NULL,
			kind     TEXT NOT NULL,
			local_id INTEGER NOT NULL,
			version  INTEGER NOT NULL,
			hash     TEXT NOT NULL,
			data     BLOB,
			PRIMARY KEY (vault_id, item_id),
			UNIQUE (vault_id, kind, local_id)
		);
		-- Remote items that couldn't be stored here yet (a tunnel whose host isn't here, a kind from a newer
		-- TuxShell, settings that couldn't be read), kept as they came (still encrypted) and tried again each sync.
		CREATE TABLE IF NOT EXISTS waiting (
			vault_id TEXT NOT NULL,
			item_id  TEXT NOT NULL,
			item     TEXT NOT NULL,
			PRIMARY KEY (vault_id, item_id)
		);
		-- Every item the server holds for a vault, as served (tombstones too), to check its signed head.
		CREATE TABLE IF NOT EXISTS remote (
			vault_id  TEXT NOT NULL,
			item_id   TEXT NOT NULL,
			version   INTEGER NOT NULL,
			key_gen   INTEGER NOT NULL,
			data_hash BLOB NOT NULL,
			PRIMARY KEY (vault_id, item_id)
		);
		-- The checked logs of the member's teams. A computer never goes back to an older or another log than it has here.
		CREATE TABLE IF NOT EXISTS team_log (
			team_id TEXT NOT NULL,
			seq     INTEGER NOT NULL,
			body    BLOB NOT NULL,
			sig     BLOB NOT NULL,
			PRIMARY KEY (team_id, seq)
		);
		-- The activity items of team vaults, the events of this computer that aren't sent yet, and the addresses of
		-- everyone seen in a team; see activity.go.
		CREATE TABLE IF NOT EXISTS activity (
			vault_id TEXT NOT NULL,
			item_id  TEXT NOT NULL,
			mine     INTEGER NOT NULL,
			data     BLOB NOT NULL,
			PRIMARY KEY (vault_id, item_id)
		);
		CREATE TABLE IF NOT EXISTS activity_queue (
			id       INTEGER PRIMARY KEY AUTOINCREMENT,
			vault_id TEXT NOT NULL,
			event    BLOB NOT NULL
		);
		CREATE TABLE IF NOT EXISTS people (
			team_id TEXT NOT NULL,
			account TEXT NOT NULL,
			email   TEXT NOT NULL,
			PRIMARY KEY (team_id, account)
		);
		-- TuxShell 1.11's tables, for one vault only; see upgrade.
		CREATE TABLE IF NOT EXISTS items (
			item_id  TEXT PRIMARY KEY,
			kind     TEXT NOT NULL,
			local_id INTEGER NOT NULL,
			version  INTEGER NOT NULL,
			hash     TEXT NOT NULL,
			UNIQUE (kind, local_id)
		);
		CREATE TABLE IF NOT EXISTS pending (item_id TEXT PRIMARY KEY, item TEXT NOT NULL);`)
	if err == nil {
		err = addLinkData(db)
	}
	if err == nil {
		err = upgrade(db)
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &State{db: db}, nil
}

// addLinkData gives the links of TuxShell 1.12 and 1.13 their data column. Those versions don't mind it.
func addLinkData(db *sql.DB) error {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('links') WHERE name = 'data'`).Scan(&n); err != nil || n > 0 {
		return err
	}
	_, err := db.Exec(`ALTER TABLE links ADD COLUMN data BLOB`)
	return err
}

// Meta keys that name an account's personal vault. TuxShell 1.11 reads only oldPin.
const (
	pinPrefix    = "pin:"
	oldPinPrefix = "vault:"
	// oldPinMoved is what 1.11 finds after the upgrade. It isn't a vault id, so 1.11 stops ("the personal vault
	// changed") instead of syncing with links it can't see, which would copy every record. Signing out and in there
	// starts it clean.
	oldPinMoved = "moved-to-a-newer-tuxshell 0"
)

const clearAll = `DELETE FROM links; DELETE FROM waiting; DELETE FROM remote; DELETE FROM meta;
	DELETE FROM items; DELETE FROM pending; DELETE FROM team_log;
	DELETE FROM activity; DELETE FROM activity_queue; DELETE FROM people;`

// upgrade moves what TuxShell 1.11 stored (links of the one personal vault) into the tables that know the vault.
// It also runs after someone went back to 1.11 and signed in there: what 1.11 wrote last is what counts then.
// Links whose vault can't be told are dropped; the next sync links identical records again.
func upgrade(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	count := func(q string, args ...any) (n int, err error) {
		err = tx.QueryRow(q, args...).Scan(&n)
		return n, err
	}
	olds, err := count(`SELECT COUNT(*) FROM meta WHERE key LIKE 'vault:%' AND value <> ?`, oldPinMoved)
	if err != nil {
		return err
	}
	pins, err := count(`SELECT COUNT(*) FROM meta WHERE key LIKE 'pin:%'`)
	if err != nil {
		return err
	}
	switch {
	case olds == 1:
		var key, value string
		if err := tx.QueryRow(`SELECT key, value FROM meta WHERE key LIKE 'vault:%' AND value <> ?`, oldPinMoved).Scan(&key, &value); err != nil {
			return err
		}
		vaultID, _, _ := strings.Cut(value, " ")
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`DELETE FROM links`, nil},
			{`DELETE FROM waiting`, nil},
			{`DELETE FROM meta WHERE key LIKE 'pin:%'`, nil},
			{`INSERT INTO links (vault_id, item_id, kind, local_id, version, hash)
				SELECT ?, item_id, kind, local_id, version, hash FROM items`, []any{vaultID}},
			{`INSERT INTO waiting (vault_id, item_id, item) SELECT ?, item_id, item FROM pending`, []any{vaultID}},
			{`INSERT INTO meta (key, value) VALUES (?, ?)`, []any{pinPrefix + strings.TrimPrefix(key, oldPinPrefix), value}},
			{`UPDATE meta SET value = ? WHERE key = ?`, []any{oldPinMoved, key}},
			{`DELETE FROM items`, nil},
			{`DELETE FROM pending`, nil},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return err
			}
		}
	case olds > 1 || pins == 0:
		// Never signed in (nothing to clear), signed out in 1.11, or no telling which vault the links belong to.
		if _, err := tx.Exec(clearAll); err != nil {
			return err
		}
	}
	return tx.Commit()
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

// vaultState is the part of the state that belongs to one vault. Everything it reads or changes stays in that vault.
type vaultState struct {
	db *sql.DB
	id string
}

func (s *State) vault(id string) vaultState { return vaultState{db: s.db, id: id} }

func (s vaultState) byItem(itemID string) (mapping, bool, error) {
	m := mapping{ItemID: itemID}
	err := s.db.QueryRow(`SELECT kind, local_id, version, hash, data FROM links WHERE vault_id = ? AND item_id = ?`, s.id, itemID).
		Scan(&m.Kind, &m.LocalID, &m.Version, &m.Hash, &m.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	return m, err == nil, err
}

// versionOf is the version of an item this computer has.
func (s vaultState) versionOf(itemID string) (uint64, bool) {
	m, ok, err := s.byItem(itemID)
	return m.Version, ok && err == nil
}

// pinVault remembers the personal vault and the highest key generation seen for an account, and refuses another
// vault or an older generation later (a server swapping in an old or different, still validly signed, vault).
func (s *State) pinVault(accountID, vaultID string, gen uint64) error {
	key := pinPrefix + accountID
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
func (s vaultState) itemOf(kind string, localID int64) (string, bool) {
	var id string
	err := s.db.QueryRow(`SELECT item_id FROM links WHERE vault_id = ? AND kind = ? AND local_id = ?`, s.id, kind, localID).Scan(&id)
	return id, err == nil
}

// localOf returns the local record linked to an item of kind.
func (s vaultState) localOf(kind, itemID string) (int64, bool) {
	var id int64
	err := s.db.QueryRow(`SELECT local_id FROM links WHERE vault_id = ? AND kind = ? AND item_id = ?`, s.id, kind, itemID).Scan(&id)
	return id, err == nil
}

func (s vaultState) all(kind string) ([]mapping, error) {
	rows, err := s.db.Query(`SELECT item_id, local_id, version, hash, data FROM links WHERE vault_id = ? AND kind = ?`, s.id, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mapping
	for rows.Next() {
		m := mapping{Kind: kind}
		if err := rows.Scan(&m.ItemID, &m.LocalID, &m.Version, &m.Hash, &m.Data); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s vaultState) put(m mapping) error { return putLink(s.db, s.id, m) }

func (s vaultState) remove(itemID string) error { return removeLink(s.db, s.id, itemID) }

// execer is the database, or a transaction in it.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// together makes f's changes in one transaction: every one alone waits for the disk, which is slow on Windows. f must
// use only tx, the database has one connection.
func (s *State) together(f func(tx execer) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func putLink(db execer, vaultID string, m mapping) error {
	_, err := db.Exec(`INSERT INTO links (vault_id, item_id, kind, local_id, version, hash, data) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (vault_id, item_id) DO UPDATE SET kind = excluded.kind, local_id = excluded.local_id,
		version = excluded.version, hash = excluded.hash, data = excluded.data`, vaultID, m.ItemID, m.Kind, m.LocalID, m.Version, m.Hash, m.Data)
	return err
}

func removeLink(db execer, vaultID, itemID string) error {
	_, err := db.Exec(`DELETE FROM links WHERE vault_id = ? AND item_id = ?`, vaultID, itemID)
	return err
}

func (s vaultState) pendingItems() ([]RemoteItem, error) {
	rows, err := s.db.Query(`SELECT item FROM waiting WHERE vault_id = ?`, s.id)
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

func (s vaultState) setPending(it RemoteItem) error {
	raw, err := json.Marshal(it)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO waiting (vault_id, item_id, item) VALUES (?, ?, ?)
		ON CONFLICT (vault_id, item_id) DO UPDATE SET item = excluded.item`, s.id, it.ID, string(raw))
	return err
}

func (s vaultState) dropPending(itemID string) error {
	_, err := s.db.Exec(`DELETE FROM waiting WHERE vault_id = ? AND item_id = ?`, s.id, itemID)
	return err
}

// forgetMissing drops the links of kind whose local record is gone, so the next full pull brings those records back.
func (s vaultState) forgetMissing(kind string, present map[int64]bool) error {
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
	_, err := s.db.Exec(clearAll)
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
func putRemote(db execer, vaultID string, e e2e.HeadEntry) error {
	_, err := db.Exec(`INSERT INTO remote (vault_id, item_id, version, key_gen, data_hash) VALUES (?, ?, ?, ?, ?)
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
