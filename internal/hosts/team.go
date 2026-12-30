package hosts

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// TeamIDBase is where the ids of team hosts start. Personal hosts count up from 1 in hosts.db, so an id tells which
// file a host is in. It is far below 2^53, so the frontend can hold it exactly.
const TeamIDBase = int64(1) << 40

// IsTeamID reports whether a host id belongs to a team vault.
func IsTeamID(id int64) bool { return id > TeamIDBase }

// SharedHost is what a team vault holds for a host: what everyone in the team sees and members with write access can
// change. What isn't here is never shared (see Own).
type SharedHost struct {
	Name      string    `json:"name"`
	Group     string    `json:"group"`
	Hostname  string    `json:"hostname"`
	User      string    `json:"user"` // the default; a member can use their own
	Port      int       `json:"port"`
	ProxyJump string    `json:"proxyJump"`
	Tags      []string  `json:"tags"`
	OS        string    `json:"os"`
	Protocol  string    `json:"protocol"`
	RDP       SharedRDP `json:"rdp"`
}

// SharedRDP is the shared part of the remote desktop options.
type SharedRDP struct {
	Domain        string    `json:"domain"`
	Size          string    `json:"size"`
	Width         int       `json:"width"`
	Height        int       `json:"height"`
	GatewayHost   string    `json:"gatewayHost"`
	GatewayPort   int       `json:"gatewayPort"`
	GatewayDomain string    `json:"gatewayDomain"`
	RemoteApp     RemoteApp `json:"remoteApp"`
}

// Own is what a member sets for a team host on this computer. It never leaves it.
type Own struct {
	User         string `json:"user"`
	IdentityFile string `json:"identityFile"`
	PasswordRef  string `json:"passwordRef"`
	Profile      string `json:"profile"`
	// RDP holds the options that open this computer to the remote one or only matter here: folders, home folder,
	// clipboard, printers, smart cards, USB, microphone, sound, window, quality and the gateway's user. The shared
	// options in it are ignored.
	RDP RDP `json:"rdp"`
}

// TeamHost is a team host as this computer uses it: the shared part with the member's own settings on top.
type TeamHost struct {
	Host
	VaultID string `json:"vaultId"`
	// Target is where the host connects, in a form to compare. Saving own settings and Approve take it, so they
	// count only for the target the member was looking at.
	Target string `json:"target"`
	// Changed means the target isn't the one the member's own settings were made for: somebody in the team changed
	// it. Until Approve, Host has no password, reference or key file and shares nothing from this computer.
	Changed bool `json:"changed"`
	// Before is the target the own settings were made for, when Changed.
	Before string `json:"before"`
	// ChangedBy is the account that last changed the shared part, "" if it was changed here and not synced yet.
	ChangedBy string `json:"changedBy"`
	// AddedBy is the account that shared it, "" if it was shared here and not synced yet. A computer that joined later
	// only knows who had changed it last by then.
	AddedBy string `json:"addedBy"`
	// SharedUser is the team's default login name and OwnUser the member's own; Host has the one that counts.
	SharedUser string `json:"sharedUser"`
	OwnUser    string `json:"ownUser"`
	// New means a teammate shared it since the member last looked at the vault (MarkSeen).
	New bool `json:"new"`
	// vault has the hosts of the same vault by name, for jump hosts.
	vault map[string]Host
}

// jump is ProxyJump with hosts looked up by name: in the vault first, as they count in Target, then in the member's own
// hosts. Other names are left for ssh_config.
func (h TeamHost) jump(own map[string]Host) string {
	return resolveJump(h.Name, h.ProxyJump, []map[string]Host{h.vault, own}, 0)
}

// ErrTargetChanged means the host's target changed after the member looked at it.
var ErrTargetChanged = errors.New("somebody in the team just changed where this host connects; check it and try again")

var errNoVault = errors.New("hosts: no vault")

// TeamStore keeps the hosts of team vaults in their own file. hosts.db stays as it is, so nothing personal has to be
// converted, and an older TuxShell can't take team hosts for personal ones and sync them into the personal vault.
type TeamStore struct {
	db *sql.DB
	// OnDelete, when set, is called with the ids of hosts whose saved passwords must go: deleted ones, and after ApproveWithout.
	OnDelete func(ids []int64)
	// OnChange, when set, is called after a shared part changed here.
	OnChange func()
}

var teamMigrations = []string{
	// AUTOINCREMENT: an id is never used again, so a new host can't inherit the saved password of a deleted one.
	`CREATE TABLE hosts (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		vault_id   TEXT NOT NULL,
		name       TEXT NOT NULL COLLATE NOCASE,
		grp        TEXT NOT NULL,
		shared     TEXT NOT NULL,
		changed_by TEXT NOT NULL DEFAULT '', -- account of who last changed it, as signed
		UNIQUE (vault_id, name)
	);
	CREATE TABLE snippets (
		id       INTEGER PRIMARY KEY AUTOINCREMENT,
		vault_id TEXT NOT NULL,
		name     TEXT NOT NULL COLLATE NOCASE,
		command  TEXT NOT NULL,
		grp      TEXT NOT NULL,
		UNIQUE (vault_id, name)
	);
	CREATE TABLE tunnels (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		vault_id    TEXT NOT NULL,
		name        TEXT NOT NULL,
		host_id     INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		kind        TEXT NOT NULL,
		bind_port   INTEGER NOT NULL,
		target_host TEXT NOT NULL,
		target_port INTEGER NOT NULL
	);
	INSERT INTO sqlite_sequence (name, seq) VALUES ('hosts', 1099511627776), ('snippets', 1099511627776), ('tunnels', 1099511627776);
	CREATE TABLE own (
		host_id        INTEGER PRIMARY KEY REFERENCES hosts(id) ON DELETE CASCADE,
		settings       TEXT NOT NULL,
		password_saved INTEGER NOT NULL DEFAULT 0,
		rdp_cert       TEXT NOT NULL DEFAULT '',
		target         TEXT NOT NULL
	);
	-- The vaults this computer has, so they show before the first sync and offline.
	CREATE TABLE vaults (
		id        TEXT PRIMARY KEY,
		team_id   TEXT NOT NULL,
		team_name TEXT NOT NULL,
		name      TEXT NOT NULL,
		read_only INTEGER NOT NULL
	);
	-- How the member's computers recognize their teams (e2e.JoinProof); synced through the personal vault.
	CREATE TABLE joins (
		id      INTEGER PRIMARY KEY AUTOINCREMENT,
		team_id TEXT NOT NULL,
		proof   TEXT NOT NULL
	);`,
	// is_new: a teammate shared it and the member hasn't been shown it yet.
	`ALTER TABLE hosts ADD COLUMN is_new INTEGER NOT NULL DEFAULT 0;`,
	// added_by: account of who shared it, as far as this computer saw: the author of the first version that came here.
	`ALTER TABLE hosts ADD COLUMN added_by TEXT NOT NULL DEFAULT '';
	UPDATE hosts SET added_by = changed_by;`,
}

// OpenTeams opens (creating if needed) the team hosts file.
func OpenTeams(path string) (*TeamStore, error) {
	db, err := openDB(path, teamMigrations)
	if err != nil {
		return nil, err
	}
	return &TeamStore{db: db}, nil
}

// Close closes the file.
func (s *TeamStore) Close() error { return s.db.Close() }

// host is the shared part as a plain Host, with nothing from this computer.
func (h SharedHost) host() Host {
	r := DefaultRDP()
	r.Clipboard = false // the member turns it on
	r.Domain, r.Size, r.Width, r.Height = h.RDP.Domain, h.RDP.Size, h.RDP.Width, h.RDP.Height
	r.Gateway = Gateway{Host: h.RDP.GatewayHost, Port: h.RDP.GatewayPort, Domain: h.RDP.GatewayDomain}
	r.RemoteApp = h.RDP.RemoteApp
	return Host{Name: h.Name, Group: h.Group, Hostname: h.Hostname, User: h.User, Port: h.Port, ProxyJump: h.ProxyJump,
		Tags: append([]string{}, h.Tags...), OS: h.OS, Protocol: h.Protocol, RDP: r}
}

// Share returns the part of h that a team vault may hold.
func Share(h Host) SharedHost {
	return SharedHost{Name: h.Name, Group: h.Group, Hostname: h.Hostname, User: h.User, Port: h.Port, ProxyJump: h.ProxyJump,
		Tags: append([]string{}, h.Tags...), OS: h.OS, Protocol: h.Protocol,
		RDP: SharedRDP{Domain: h.RDP.Domain, Size: h.RDP.Size, Width: h.RDP.Width, Height: h.RDP.Height,
			GatewayHost: h.RDP.Gateway.Host, GatewayPort: h.RDP.Gateway.Port, GatewayDomain: h.RDP.Gateway.Domain,
			RemoteApp: h.RDP.RemoteApp}}
}

// clean normalizes and checks a shared host with the same rules as a personal one.
func (h SharedHost) clean() (SharedHost, error) {
	x := h.host()
	x.Normalize()
	if x.Protocol == ProtocolSerial {
		return h, &ValidationError{Field: "protocol", Message: "A serial console is on this computer's own port, so it can't be shared"}
	}
	if err := x.Validate(); err != nil {
		return h, err
	}
	if x.Hostname == "" {
		return h, &ValidationError{Field: "hostname", Message: "Host is required"}
	}
	return Share(x), nil
}

// with puts the member's own settings on top of the shared part.
func (h SharedHost) with(o Own) Host {
	x := h.host()
	if o.User != "" {
		x.User = o.User
	}
	x.IdentityFile, x.PasswordRef, x.Profile = o.IdentityFile, o.PasswordRef, o.Profile
	shared := x.RDP
	x.RDP = o.RDP
	x.RDP.Domain, x.RDP.Size, x.RDP.Width, x.RDP.Height = shared.Domain, shared.Size, shared.Width, shared.Height
	x.RDP.RemoteApp = shared.RemoteApp
	x.RDP.Gateway = shared.Gateway
	x.RDP.Gateway.User = o.RDP.Gateway.User
	return x
}

// target describes where a host connects: everything that decides which computer gets the login. byName are the
// vault's hosts, because a jump host's address counts too.
func (h SharedHost) target(ownUser string, byName map[string]Host) string {
	user := h.User
	if ownUser != "" {
		user = ownUser // the team's default doesn't matter then
	}
	var b strings.Builder
	b.WriteString(h.Protocol + "://" + Address(Host{Hostname: strings.ToLower(h.Hostname), User: user, Port: h.Port}))
	if h.ProxyJump != "" {
		b.WriteString(" via " + ResolveJump(h.Name, h.ProxyJump, byName))
	}
	if h.Protocol == ProtocolRDP {
		if h.RDP.Domain != "" {
			b.WriteString(" domain " + h.RDP.Domain)
		}
		if a := h.RDP.RemoteApp; a.Program != "" { // the login starts it
			b.WriteString(" app " + strconv.Quote(a.Program))
			if a.Args != "" {
				b.WriteString(" with " + strconv.Quote(a.Args))
			}
		}
		if h.RDP.GatewayHost != "" {
			b.WriteString(" gateway " + h.RDP.GatewayDomain + `\` + Address(Host{Hostname: strings.ToLower(h.RDP.GatewayHost), Port: h.RDP.GatewayPort}))
		}
	}
	return b.String()
}

// querier is a database or a transaction.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// list reads the hosts of one vault, or of all when vaultID is "".
func (s *TeamStore) list(q querier, vaultID string) ([]TeamHost, error) {
	rows, err := q.Query(`SELECT h.id, h.vault_id, h.shared, h.changed_by, h.added_by, h.is_new, o.settings, COALESCE(o.password_saved, 0), COALESCE(o.rdp_cert, ''), COALESCE(o.target, '')
		FROM hosts h LEFT JOIN own o ON o.host_id = h.id WHERE ?1 = '' OR h.vault_id = ?1
		ORDER BY h.vault_id, h.grp = '', h.grp COLLATE NOCASE, h.name`, vaultID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type row struct {
		id           int64
		vault        string
		shared       SharedHost
		own          *Own
		saved        bool
		cert, target string
		by, added    string
		isNew        bool
	}
	var all []row
	byVault := map[string]map[string]Host{}
	for rows.Next() {
		var r row
		var shared string
		var own sql.NullString
		if err := rows.Scan(&r.id, &r.vault, &shared, &r.by, &r.added, &r.isNew, &own, &r.saved, &r.cert, &r.target); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(shared), &r.shared); err != nil {
			return nil, err
		}
		if own.Valid {
			r.own = &Own{}
			if err := json.Unmarshal([]byte(own.String), r.own); err != nil {
				return nil, err
			}
		}
		if byVault[r.vault] == nil {
			byVault[r.vault] = map[string]Host{}
		}
		byVault[r.vault][strings.ToLower(r.shared.Name)] = r.shared.host()
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]TeamHost, 0, len(all))
	for _, r := range all {
		t := TeamHost{VaultID: r.vault, ChangedBy: r.by, AddedBy: r.added, SharedUser: r.shared.User, New: r.isNew, vault: byVault[r.vault]}
		if r.own == nil {
			t.Host = r.shared.host()
			t.Target = r.shared.target("", byVault[r.vault])
		} else {
			t.OwnUser = r.own.User
			t.Target = r.shared.target(r.own.User, byVault[r.vault])
			if t.Changed = t.Target != r.target; t.Changed {
				t.Before = r.target
				// Nothing of the member's goes to the new target, whoever asks for this host.
				t.Host = r.shared.with(Own{User: r.own.User, Profile: r.own.Profile, RDP: SharedHost{}.host().RDP})
			} else {
				t.Host = r.shared.with(*r.own)
				t.PasswordSaved = r.saved
			}
			// Kept while changed: another certificate must still give the usual warning.
			t.RDPCert = r.cert
		}
		t.ID = r.id
		out = append(out, t)
	}
	return out, nil
}

// List returns the hosts of one vault, or of every vault when vaultID is "".
func (s *TeamStore) List(vaultID string) ([]TeamHost, error) { return s.list(s.db, vaultID) }

func (s *TeamStore) get(q querier, id int64) (TeamHost, error) {
	// The whole vault, because jump hosts are part of the target.
	rows, err := q.Query(`SELECT vault_id FROM hosts WHERE id = ?`, id)
	if err != nil {
		return TeamHost{}, err
	}
	var vault string
	found := rows.Next()
	if found {
		err = rows.Scan(&vault)
	}
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return TeamHost{}, err
	}
	if !found {
		return TeamHost{}, ErrNotFound
	}
	list, err := s.list(q, vault)
	if err != nil {
		return TeamHost{}, err
	}
	for _, h := range list {
		if h.ID == id {
			return h, nil
		}
	}
	return TeamHost{}, ErrNotFound
}

// Get returns one host.
func (s *TeamStore) Get(id int64) (TeamHost, error) { return s.get(s.db, id) }

// SaveShared validates and stores the shared part of a host: a new one (id 0) or an existing one of that vault. It
// never touches the member's own settings, so a synced change can't approve itself.
func (s *TeamStore) SaveShared(vaultID string, id int64, h SharedHost) (int64, SharedHost, error) {
	if vaultID == "" {
		return id, h, errNoVault
	}
	h, err := h.clean()
	if err != nil {
		return id, h, err
	}
	data, err := json.Marshal(h)
	if err != nil {
		return id, h, err
	}
	id, err = s.write(id, `INSERT INTO hosts (name, grp, shared, vault_id) VALUES (?, ?, ?, ?)`,
		`UPDATE hosts SET name = ?, grp = ?, shared = ?, changed_by = '' WHERE vault_id = ? AND id = ?`, h.Name, h.Group, string(data), vaultID)
	if err != nil {
		err = nameTaken(err)
	}
	return id, h, err
}

// inTarget runs f in a transaction, only if the host still connects to target.
func (s *TeamStore) inTarget(id int64, target string, f func(tx *sql.Tx, h TeamHost) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	h, err := s.get(tx, id)
	if err != nil {
		return err
	}
	if h.Target != target {
		return ErrTargetChanged
	}
	if err := f(tx, h); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveOwn stores the member's own settings for a host whose target they were shown. A changed target has to be
// approved first: the form was filled without the settings held back, and saving it would lose them.
func (s *TeamStore) SaveOwn(id int64, o Own, target string) error {
	return s.inTarget(id, target, func(tx *sql.Tx, h TeamHost) error {
		if h.Changed {
			return ErrTargetChanged
		}
		if err := s.putOwn(tx, h, o); err != nil {
			return err
		}
		return s.approve(tx, id)
	})
}

// putOwn checks and writes own settings; approve must follow.
func (s *TeamStore) putOwn(tx *sql.Tx, h TeamHost, o Own) error {
	x := h.Host
	x.User, x.IdentityFile, x.PasswordRef, x.Profile = o.User, o.IdentityFile, o.PasswordRef, o.Profile
	x.RDP = o.RDP
	if h.Protocol != ProtocolRDP {
		x.RDP = SharedHost{}.host().RDP
	}
	x.RDP.normalize()
	if err := x.RDP.validate(); err != nil {
		return err
	}
	rdp := ownRDP(x.RDP)
	x.Normalize()
	if err := x.Validate(); err != nil {
		return err
	}
	o = Own{User: x.User, IdentityFile: x.IdentityFile, PasswordRef: x.PasswordRef, Profile: x.Profile, RDP: rdp}
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO own (host_id, settings, target) VALUES (?, ?, '')
			ON CONFLICT (host_id) DO UPDATE SET settings = excluded.settings`, h.ID, string(data)); err != nil {
		return err
	}
	return nil
}

// SaveHost stores both parts of a host from the form: a new one (id 0) or an existing one of that vault. target is what
// the form was opened with. The member typed the new target, so their own settings count for it right away; if a teammate
// changed the host meanwhile, nothing is saved.
func (s *TeamStore) SaveHost(vaultID string, id int64, h SharedHost, o Own, target string) (TeamHost, error) {
	if vaultID == "" {
		return TeamHost{}, errNoVault
	}
	h, err := h.clean()
	if err != nil {
		return TeamHost{}, err
	}
	data, err := json.Marshal(h)
	if err != nil {
		return TeamHost{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return TeamHost{}, err
	}
	defer func() { _ = tx.Rollback() }()
	hasOwn, sharedChanged := false, true
	if id == 0 {
		res, err := tx.Exec(`INSERT INTO hosts (name, grp, shared, vault_id) VALUES (?, ?, ?, ?)`, h.Name, h.Group, string(data), vaultID)
		if err != nil {
			return TeamHost{}, nameTaken(err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return TeamHost{}, err
		}
	} else {
		cur, err := s.get(tx, id)
		if err != nil {
			return TeamHost{}, err
		}
		if cur.VaultID != vaultID {
			return TeamHost{}, ErrNotFound
		}
		if cur.Changed || cur.Target != target {
			return TeamHost{}, ErrTargetChanged
		}
		var old string
		if err := tx.QueryRow(`SELECT shared, EXISTS (SELECT 1 FROM own WHERE host_id = hosts.id) FROM hosts WHERE id = ?`, id).Scan(&old, &hasOwn); err != nil {
			return TeamHost{}, err
		}
		if sharedChanged = old != string(data); sharedChanged {
			if _, err := tx.Exec(`UPDATE hosts SET name = ?, grp = ?, shared = ?, changed_by = '' WHERE id = ?`, h.Name, h.Group, string(data), id); err != nil {
				return TeamHost{}, nameTaken(err)
			}
		}
	}
	// Without settings of their own, there is nothing to ask the member about when the host changes.
	if o.RDP.normalize(); hasOwn || !o.empty(h.Protocol) {
		cur, err := s.get(tx, id)
		if err != nil {
			return TeamHost{}, err
		}
		if err := s.putOwn(tx, cur, o); err != nil {
			return TeamHost{}, err
		}
		if err := s.approve(tx, id); err != nil {
			return TeamHost{}, err
		}
	}
	saved, err := s.get(tx, id)
	if err != nil {
		return TeamHost{}, err
	}
	if err := tx.Commit(); err != nil {
		return TeamHost{}, err
	}
	if sharedChanged {
		s.changed()
	}
	return saved, nil
}

// ownRDP leaves out the options the vault decides, so own settings don't hold an old copy of them.
func ownRDP(r RDP) RDP {
	d := SharedHost{}.host().RDP
	d.normalize()
	r.Domain, r.Size, r.Width, r.Height, r.RemoteApp = d.Domain, d.Size, d.Width, d.Height, d.RemoteApp
	r.Gateway = Gateway{User: r.Gateway.User}
	return r
}

// empty reports whether nothing differs from a host nobody set anything for.
func (o Own) empty(protocol string) bool {
	none := Own{RDP: SharedHost{}.host().RDP}
	none.RDP.normalize()
	if o.RDP = ownRDP(o.RDP); protocol != ProtocolRDP {
		o.RDP = none.RDP
	}
	a, _ := json.Marshal(o)
	b, _ := json.Marshal(none)
	return string(a) == string(b)
}

func nameTaken(err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed: hosts.vault_id, hosts.name") {
		return &ValidationError{Field: "name", Message: "A host with this name already exists"}
	}
	return err
}

// approve makes the own settings count for the current target (which has the own user in it).
func (s *TeamStore) approve(tx *sql.Tx, id int64) error {
	h, err := s.get(tx, id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE own SET target = ? WHERE host_id = ?`, h.Target, id)
	return err
}

// Approve lets the own settings be used for a changed target, after the member was shown it.
func (s *TeamStore) Approve(id int64, target string) error {
	return s.inTarget(id, target, func(tx *sql.Tx, _ TeamHost) error { return s.approve(tx, id) })
}

// ApproveWithout accepts a changed target but drops what the member had saved for the old one: password, reference, key
// file and what the remote desktop could use of this computer. OnDelete then removes the password from the keyring.
func (s *TeamStore) ApproveWithout(id int64, target string) error {
	err := s.inTarget(id, target, func(tx *sql.Tx, h TeamHost) error {
		var data string
		err := tx.QueryRow(`SELECT settings FROM own WHERE host_id = ?`, id).Scan(&data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var o Own
		if err := json.Unmarshal([]byte(data), &o); err != nil {
			return err
		}
		if err := s.putOwn(tx, h, Own{User: o.User, Profile: o.Profile, RDP: SharedHost{}.host().RDP}); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE own SET password_saved = 0 WHERE host_id = ?`, id); err != nil {
			return err
		}
		return s.approve(tx, id)
	})
	if err == nil {
		s.deleted([]int64{id})
	}
	return err
}

// savedPasswords returns the hosts the keyring has a password for, also while it is held back.
func (s *TeamStore) savedPasswords() ([]int64, error) {
	rows, err := s.db.Query(`SELECT host_id FROM own WHERE password_saved = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ownRow makes sure a host has own settings, made for its current target.
func (s *TeamStore) ownRow(tx *sql.Tx, id int64) error {
	data, err := json.Marshal(Own{RDP: SharedHost{}.host().RDP})
	if err != nil {
		return err
	}
	res, err := tx.Exec(`INSERT INTO own (host_id, settings, target) VALUES (?, ?, '') ON CONFLICT (host_id) DO NOTHING`, id, string(data))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return s.approve(tx, id)
}

// SetPasswordSaved records whether the keyring has a password for the host. A password can be saved only for a target
// the member approved; forgetting one always works.
func (s *TeamStore) SetPasswordSaved(id int64, saved bool, target string) error {
	if !saved {
		_, err := s.db.Exec(`UPDATE own SET password_saved = 0 WHERE host_id = ?`, id)
		return err
	}
	return s.inTarget(id, target, func(tx *sql.Tx, h TeamHost) error {
		if h.Changed {
			return ErrTargetChanged
		}
		if err := s.ownRow(tx, id); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE own SET password_saved = 1 WHERE host_id = ?`, id)
		return err
	})
}

// SetRDPCert records the certificate trusted for a remote desktop.
func (s *TeamStore) SetRDPCert(id int64, fingerprint, target string) error {
	return s.inTarget(id, target, func(tx *sql.Tx, _ TeamHost) error {
		if err := s.ownRow(tx, id); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE own SET rdp_cert = ? WHERE host_id = ?`, fingerprint, id)
		return err
	})
}

// Delete removes a host of a vault with the member's own settings for it.
func (s *TeamStore) Delete(vaultID string, id int64) error {
	if err := s.remove(`DELETE FROM hosts WHERE id = ? AND vault_id = ?`, id, vaultID); err != nil {
		return err
	}
	s.deleted([]int64{id})
	return nil
}

// DeleteVault removes everything of a vault from this computer (the member left or was removed).
func (s *TeamStore) DeleteVault(vaultID string) error {
	list, err := s.List(vaultID)
	if err != nil || vaultID == "" {
		return err
	}
	// Tunnels and own settings go with their hosts.
	if _, err := s.db.Exec(`DELETE FROM hosts WHERE vault_id = ?`, vaultID); err != nil {
		return err
	}
	for _, q := range []string{`DELETE FROM snippets WHERE vault_id = ?`, `DELETE FROM vaults WHERE id = ?`} {
		if _, err := s.db.Exec(q, vaultID); err != nil {
			return err
		}
	}
	ids := make([]int64, len(list))
	for i, h := range list {
		ids[i] = h.ID
	}
	s.deleted(ids)
	return nil
}

func (s *TeamStore) deleted(ids []int64) {
	if s.OnDelete != nil && len(ids) > 0 {
		s.OnDelete(ids)
	}
}

func (s *TeamStore) changed() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

// MarkNew notes that a teammate's host just came here.
func (s *TeamStore) MarkNew(vaultID string, id int64) error {
	_, err := s.db.Exec(`UPDATE hosts SET is_new = 1 WHERE id = ? AND vault_id = ?`, id, vaultID)
	return err
}

// MarkSeen notes that the member was shown the new hosts of a vault. It is only about this computer: nothing syncs.
func (s *TeamStore) MarkSeen(vaultID string) error {
	_, err := s.db.Exec(`UPDATE hosts SET is_new = 0 WHERE vault_id = ? AND is_new = 1`, vaultID)
	return err
}

// Shared returns the shared parts of a vault's hosts by id, as they sync.
func (s *TeamStore) Shared(vaultID string) (map[int64]SharedHost, error) {
	rows, err := s.db.Query(`SELECT id, shared FROM hosts WHERE vault_id = ?`, vaultID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]SharedHost{}
	for rows.Next() {
		var id int64
		var data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		var h SharedHost
		if err := json.Unmarshal([]byte(data), &h); err != nil {
			return nil, err
		}
		out[id] = h
	}
	return out, rows.Err()
}
