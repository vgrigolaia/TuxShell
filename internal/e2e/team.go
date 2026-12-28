package e2e

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The team log: a team is a list of signed records, each naming the hash of the one before. Every client replays it
// and works out for itself who is in the team and what they may do; the server only stores it. The team's id is the
// hash of the first record, so nobody can put another log in its place. Admins sign with their own identity keys, and
// a record counts only if its signer had the right to make it at that point in the log.
//
// What a signature can't show is a log that was cut short or forked by the server together with a former admin. That
// is caught by Contains (this computer saw a newer or another record before), by team vault heads, which name the
// newest record their signer knows (TeamHead), and for a new member by CheckJoined.

// Role is a member's role in a team.
type Role string

// The roles. There is exactly one owner.
const (
	RoleOwner  Role = "owner"  // everything, and the only one who manages admins, transfers and deletes the team
	RoleAdmin  Role = "admin"  // members, vaults and access; reads and writes every vault
	RoleMember Role = "member" // what they were given, per vault
)

// Access is what a member may do in one vault.
type Access int

// The kinds of access, in rising order.
const (
	AccessNone Access = iota
	AccessRead
	AccessWrite
)

// The kinds of records.
const (
	TeamCreate      = "create"
	TeamRename      = "rename"
	TeamAddMember   = "add member"
	TeamSetRole     = "set role"
	TeamRemove      = "remove member"
	TeamLeave       = "leave"
	TeamTransfer    = "transfer owner"
	TeamDelete      = "delete"
	TeamCreateVault = "create vault"
	TeamRenameVault = "rename vault"
	TeamDeleteVault = "delete vault"
	TeamSetAccess   = "set access"
	TeamRotateKey   = "rotate key"
)

const (
	teamV1        = 1
	teamPurpose   = "team record"
	maxTeamRecord = 64 * 1024
	maxTeamName   = 60 // letters
	maxSealedName = 1024
)

var (
	// ErrTeamLog means a record doesn't fit the log: a bad signature, a broken chain or a missing right.
	ErrTeamLog = errors.New("e2e: the team log doesn't check out")
	// ErrTeamNewer means a newer TuxShell made the record. Guessing what it does isn't safe, so the log stops there.
	ErrTeamNewer = errors.New("e2e: the team was changed by a newer version of TuxShell")
)

func badLog(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrTeamLog, fmt.Sprintf(format, args...))
}

// VaultAccess is a member's access to one vault, inside a record.
type VaultAccess struct {
	Vault  string `json:"vault"`
	Access Access `json:"access"`
}

// TeamRecord is one change to a team. Which fields count depends on Type; the others must be empty.
type TeamRecord struct {
	V    int    `json:"v"`
	Team string `json:"team,omitempty"` // empty in the first record, whose hash is the id
	Seq  uint64 `json:"seq"`            // 1 for the first record
	Prev []byte `json:"prev,omitempty"` // hash of the record before
	// At is the signer's clock (unix seconds), only for showing. Nothing depends on it: the order is the chain's.
	At   int64  `json:"at"`
	By   string `json:"by"` // the signer's account
	Type string `json:"type"`

	Name     string        `json:"name,omitempty"`     // create, rename
	Account  string        `json:"account,omitempty"`  // the member the record is about
	EmailTag []byte        `json:"emailTag,omitempty"` // create, add member: see EmailTag
	EncKey   []byte        `json:"encKey,omitempty"`   // create, add member
	SigKey   []byte        `json:"sigKey,omitempty"`   // create, add member
	Invite   []byte        `json:"invite,omitempty"`   // add member: InviteTag, so an invite works once
	Role     Role          `json:"role,omitempty"`     // add member, set role
	Access   []VaultAccess `json:"access,omitempty"`   // add member, set role (to member), set access
	Vault    string        `json:"vault,omitempty"`    // the vault the record is about
	KeyGen   uint64        `json:"keyGen,omitempty"`   // create vault, rotate key
	// KeyCheck is the commitment to the vault key of KeyGen (create vault, rotate key). Whoever hands a member the
	// key, the member can tell it's the one the admin made.
	KeyCheck  []byte `json:"keyCheck,omitempty"`
	VaultName []byte `json:"vaultName,omitempty"` // create vault, rename vault, rotate key: sealed with the vault key
}

// SignedRecord is a record as it is stored and sent: the exact bytes that were signed.
type SignedRecord struct {
	Body []byte `json:"b"`
	Sig  []byte `json:"s"`
}

func teamMessage(body []byte) []byte { return context("tuxshell-sync v1 team record", body) }

func (r SignedRecord) hash() [32]byte {
	return sha256.Sum256(context("tuxshell-sync v1 team record hash", r.Body))
}

// TeamMember is someone in the team.
type TeamMember struct {
	Account  string
	Role     Role
	EmailTag []byte
	EncKey   []byte
	SigKey   []byte
	access   map[string]Access // by vault; only for RoleMember
}

// TeamVault is a vault of the team.
type TeamVault struct {
	ID       string
	KeyGen   uint64
	KeyCheck []byte
	Name     []byte // sealed; see OpenVaultName
	// Stale: someone who had the key, or could write, no longer may. An admin's app has to rotate the key.
	Stale bool
}

// Team is what a log adds up to. It is never changed in place: Apply returns a new one.
type Team struct {
	ID      string
	Name    string
	Deleted bool
	Members map[string]TeamMember
	Vaults  map[string]TeamVault

	hashes  [][32]byte        // of every record
	invites map[string]bool   // used invite tags
	vaulted map[string]bool   // every vault id ever used
	added   map[string]added  // how each member came in, by account
	writers map[string][]byte // signing keys of accounts that could write to a vault and no longer may, by writerKey
}

func writerKey(vaultID, account string) string { return vaultID + " " + account }

// added is who signed a member in, and with which invite (none for the one who made the team).
type added struct {
	signer [32]byte // key fingerprint
	invite string
}

// Seq is the number of the newest record.
func (t *Team) Seq() uint64 { return uint64(len(t.hashes)) }

// Hash is the hash of the newest record.
func (t *Team) Hash() [32]byte { return t.hashes[len(t.hashes)-1] }

// Contains reports whether the log has this record. A computer remembers the newest record it saw; a log without it
// is an older copy or another branch, and must be refused.
func (t *Team) Contains(seq uint64, hash [32]byte) bool {
	return seq >= 1 && seq <= t.Seq() && t.hashes[seq-1] == hash
}

// Access is what an account may do in a vault now.
func (t *Team) Access(account, vaultID string) Access {
	m, ok := t.Members[account]
	if _, known := t.Vaults[vaultID]; !ok || !known || t.Deleted {
		return AccessNone
	}
	if m.isAdmin() {
		return AccessWrite
	}
	return m.access[vaultID]
}

func (m TeamMember) isAdmin() bool { return m.Role == RoleOwner || m.Role == RoleAdmin }

// Is checks that the log has this account with the keys of id. A client checks itself before it trusts a team.
func (t *Team) Is(account string, id *Identity) bool {
	m, ok := t.Members[account]
	return ok && bytes.Equal(m.EncKey, id.EncryptionPublicKey()) && bytes.Equal(m.SigKey, id.SigningPublicKey())
}

// EmailTag ties an account to its email address without putting the address in the log, which is kept for as long as
// the team exists. The server tells the addresses; clients check them against the tag the admin signed.
func EmailTag(account, email string) []byte {
	h := sha256.Sum256(context("tuxshell-sync v1 team email", []byte(account), []byte(normEmail(email))))
	return h[:]
}

func normEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// HasEmail checks an address the server gave for a member.
func (m TeamMember) HasEmail(email string) bool {
	return subtle.ConstantTimeCompare(m.EmailTag, EmailTag(m.Account, email)) == 1
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// hiddenRunes are characters nobody can see: controls, zero-width ones and those that change the text direction. It's
// a fixed list, not unicode.IsPrint, because every client and the server must judge a record the same way forever, and
// Go's tables change with each Unicode version. The server has the same list (teamlog.ts).
var hiddenRunes = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x0000, 0x001f, 1}, {0x007f, 0x009f, 1}, {0x00ad, 0x00ad, 1}, {0x061c, 0x061c, 1}, {0x180e, 0x180e, 1},
		{0x200b, 0x200f, 1}, {0x2028, 0x202e, 1}, {0x2060, 0x206f, 1}, {0xfeff, 0xfeff, 1}, {0xfff9, 0xfffb, 1},
	},
	R32: []unicode.Range32{{0xe0000, 0xe0fff, 1}},
}

func checkName(s string) error {
	if s == "" || s != strings.Trim(s, " ") || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxTeamName ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(hiddenRunes, r) }) {
		return badLog("bad name")
	}
	return nil
}

func checkKeys(encKey, sigKey []byte) error {
	if _, err := kem().NewPublicKey(encKey); err != nil {
		return badLog("bad encryption key")
	}
	if !validSigningKey(sigKey) {
		return badLog("bad signing key")
	}
	return nil
}

// only returns r with just the fields its type uses.
func (r TeamRecord) only() (TeamRecord, error) {
	o := TeamRecord{V: r.V, Team: r.Team, Seq: r.Seq, Prev: r.Prev, At: r.At, By: r.By, Type: r.Type}
	switch r.Type {
	case TeamCreate:
		o.Name, o.EmailTag, o.EncKey, o.SigKey = r.Name, r.EmailTag, r.EncKey, r.SigKey
	case TeamRename:
		o.Name = r.Name
	case TeamAddMember:
		o.Account, o.EmailTag, o.EncKey, o.SigKey, o.Invite = r.Account, r.EmailTag, r.EncKey, r.SigKey, r.Invite
		o.Role, o.Access = r.Role, r.Access
	case TeamSetRole:
		o.Account, o.Role, o.Access = r.Account, r.Role, r.Access
	case TeamSetAccess:
		o.Account, o.Access = r.Account, r.Access
	case TeamRemove, TeamTransfer:
		o.Account = r.Account
	case TeamLeave, TeamDelete:
	case TeamCreateVault, TeamRotateKey:
		o.Vault, o.KeyGen, o.KeyCheck, o.VaultName = r.Vault, r.KeyGen, r.KeyCheck, r.VaultName
	case TeamRenameVault:
		o.Vault, o.VaultName = r.Vault, r.VaultName
	case TeamDeleteVault:
		o.Vault = r.Vault
	default:
		return o, ErrTeamNewer
	}
	return o, nil
}

// parseRecord reads a record and refuses any that isn't written exactly the way this package writes it, so two
// clients can't read one record differently.
func parseRecord(body []byte) (TeamRecord, error) {
	var r TeamRecord
	if len(body) > maxTeamRecord {
		return r, badLog("record too large")
	}
	var v struct {
		V    int    `json:"v"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return r, badLog("unreadable record")
	}
	if v.V > teamV1 {
		return r, ErrTeamNewer
	}
	if _, err := (TeamRecord{Type: v.Type}).only(); err != nil {
		return r, err
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return r, badLog("unreadable record")
	}
	o, err := r.only()
	if err != nil {
		return r, err
	}
	same, err := json.Marshal(o)
	if err != nil || r.V != teamV1 || !bytes.Equal(same, body) {
		return r, badLog("unexpected fields in %q", r.Type)
	}
	return r, nil
}

// clone copies what Apply changes. Slices inside members and vaults are never changed, only replaced.
func (t *Team) clone() *Team {
	n := *t
	n.Members = make(map[string]TeamMember, len(t.Members))
	for k, m := range t.Members {
		m.access = maps.Clone(m.access)
		n.Members[k] = m
	}
	n.Vaults = maps.Clone(t.Vaults)
	n.invites = maps.Clone(t.invites)
	n.vaulted = maps.Clone(t.vaulted)
	n.added = maps.Clone(t.added)
	n.writers = maps.Clone(t.writers)
	n.hashes = append([][32]byte(nil), t.hashes...)
	return &n
}

// startTeam reads the first record.
func startTeam(s SignedRecord) (*Team, error) {
	r, err := parseRecord(s.Body)
	if err != nil {
		return nil, err
	}
	if r.Type != TeamCreate || r.Seq != 1 || r.Team != "" || len(r.Prev) != 0 {
		return nil, badLog("it doesn't start with the team's creation")
	}
	if !idRe.MatchString(r.By) || len(r.EmailTag) != sha256.Size {
		return nil, badLog("bad account")
	}
	if err := checkName(r.Name); err != nil {
		return nil, err
	}
	if err := checkKeys(r.EncKey, r.SigKey); err != nil {
		return nil, err
	}
	if Verify(r.SigKey, teamPurpose, teamMessage(s.Body), s.Sig) != nil {
		return nil, badLog("record 1: bad signature")
	}
	h := s.hash()
	return &Team{
		ID: base64.RawURLEncoding.EncodeToString(h[:]), Name: r.Name,
		Members: map[string]TeamMember{r.By: {Account: r.By, Role: RoleOwner, EmailTag: r.EmailTag, EncKey: r.EncKey, SigKey: r.SigKey}},
		Vaults:  map[string]TeamVault{},
		hashes:  [][32]byte{h}, invites: map[string]bool{}, vaulted: map[string]bool{},
		added: map[string]added{r.By: {signer: keyFingerprint(r.SigKey)}}, writers: map[string][]byte{},
	}, nil
}

// ReplayTeam checks a whole log from its first record. teamID is the team the caller expects.
func ReplayTeam(teamID string, log []SignedRecord) (*Team, error) {
	if len(log) == 0 {
		return nil, badLog("it's empty")
	}
	t, err := startTeam(log[0])
	if err != nil {
		return nil, err
	}
	if t.ID != teamID {
		return nil, badLog("it belongs to another team")
	}
	for _, s := range log[1:] {
		if err := t.apply(s); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// Apply checks the next record and returns the team after it. t stays as it was.
func (t *Team) Apply(s SignedRecord) (*Team, error) {
	n := t.clone()
	if err := n.apply(s); err != nil {
		return nil, err
	}
	return n, nil
}

// apply changes t; after an error t must be thrown away.
func (t *Team) apply(s SignedRecord) error {
	r, err := parseRecord(s.Body)
	if err != nil {
		return err
	}
	last := t.Hash()
	if t.Deleted {
		return badLog("a record after the team was deleted")
	}
	if r.Team != t.ID || r.Seq != t.Seq()+1 || !bytes.Equal(r.Prev, last[:]) {
		return badLog("record %d doesn't follow record %d", r.Seq, t.Seq())
	}
	by, ok := t.Members[r.By]
	if !ok {
		return badLog("record %d is by someone who isn't in the team", r.Seq)
	}
	if Verify(by.SigKey, teamPurpose, teamMessage(s.Body), s.Sig) != nil {
		return badLog("record %d: bad signature", r.Seq)
	}
	if err := t.change(by, r); err != nil {
		return err
	}
	t.hashes = append(t.hashes, s.hash())
	return nil
}

// change checks the signer's right to r and carries it out.
func (t *Team) change(by TeamMember, r TeamRecord) error {
	denied := badLog("record %d: %s %s may not do %q", r.Seq, by.Role, by.Account, r.Type)
	owner := by.Role == RoleOwner
	if !by.isAdmin() && r.Type != TeamLeave {
		return denied
	}
	switch r.Type {
	case TeamRename:
		if err := checkName(r.Name); err != nil {
			return err
		}
		t.Name = r.Name
	case TeamAddMember:
		if r.Role == RoleAdmin && !owner {
			return denied
		}
		return t.addMember(r)
	case TeamSetRole:
		m, ok := t.Members[r.Account]
		if !owner {
			return denied
		}
		if !ok || m.Role == RoleOwner || m.Role == r.Role {
			return badLog("record %d: bad role change", r.Seq)
		}
		access, err := t.accessList(r.Role, r.Access)
		if err != nil {
			return err
		}
		before := t.accessOf(r.Account)
		m.Role, m.access = r.Role, access
		t.Members[r.Account] = m
		t.markStale(m, before)
	case TeamSetAccess:
		m, ok := t.Members[r.Account]
		if !ok || m.Role != RoleMember || len(r.Access) == 0 {
			return badLog("record %d: bad access change", r.Seq)
		}
		before := t.accessOf(r.Account)
		seen := map[string]bool{}
		for _, a := range r.Access {
			if _, ok := t.Vaults[a.Vault]; !ok || seen[a.Vault] || a.Access < AccessNone || a.Access > AccessWrite {
				return badLog("record %d: bad access", r.Seq)
			}
			seen[a.Vault] = true
			if a.Access == AccessNone {
				delete(m.access, a.Vault)
			} else {
				m.access[a.Vault] = a.Access
			}
		}
		t.markStale(m, before)
	case TeamRemove:
		m, ok := t.Members[r.Account]
		if !ok || m.Role == RoleOwner || r.Account == by.Account {
			return badLog("record %d: can't remove this member", r.Seq)
		}
		if m.Role == RoleAdmin && !owner {
			return denied
		}
		t.drop(r.Account)
	case TeamLeave:
		if owner {
			return badLog("record %d: the owner can't leave", r.Seq)
		}
		t.drop(by.Account)
	case TeamTransfer:
		m, ok := t.Members[r.Account]
		if !owner {
			return denied
		}
		if !ok || m.Role != RoleAdmin {
			return badLog("record %d: the new owner must be an admin", r.Seq)
		}
		m.Role, by.Role = RoleOwner, RoleAdmin
		t.Members[m.Account], t.Members[by.Account] = m, by
	case TeamDelete:
		if !owner {
			return denied
		}
		t.Deleted = true
	case TeamCreateVault:
		if !idRe.MatchString(r.Vault) || t.vaulted[r.Vault] || r.KeyGen != 1 || !validVaultFields(r) {
			return badLog("record %d: bad vault", r.Seq)
		}
		t.vaulted[r.Vault] = true
		t.Vaults[r.Vault] = TeamVault{ID: r.Vault, KeyGen: 1, KeyCheck: r.KeyCheck, Name: r.VaultName}
	case TeamRotateKey:
		v, ok := t.Vaults[r.Vault]
		if !ok || r.KeyGen != v.KeyGen+1 || !validVaultFields(r) || bytes.Equal(r.KeyCheck, v.KeyCheck) {
			return badLog("record %d: bad key rotation", r.Seq)
		}
		t.Vaults[r.Vault] = TeamVault{ID: r.Vault, KeyGen: r.KeyGen, KeyCheck: r.KeyCheck, Name: r.VaultName}
	case TeamRenameVault:
		v, ok := t.Vaults[r.Vault]
		if !ok || len(r.VaultName) == 0 || len(r.VaultName) > maxSealedName {
			return badLog("record %d: bad vault name", r.Seq)
		}
		v.Name = r.VaultName
		t.Vaults[r.Vault] = v
	case TeamDeleteVault:
		if _, ok := t.Vaults[r.Vault]; !ok {
			return badLog("record %d: no such vault", r.Seq)
		}
		delete(t.Vaults, r.Vault)
		for _, m := range t.Members {
			delete(m.access, r.Vault)
		}
	default: // a second "create"
		return badLog("record %d: unexpected %q", r.Seq, r.Type)
	}
	return nil
}

func validVaultFields(r TeamRecord) bool {
	return len(r.KeyCheck) == sha256.Size && len(r.VaultName) > 0 && len(r.VaultName) <= maxSealedName
}

func (t *Team) addMember(r TeamRecord) error {
	if _, ok := t.Members[r.Account]; ok || !idRe.MatchString(r.Account) || len(r.EmailTag) != sha256.Size {
		return badLog("record %d: bad account", r.Seq)
	}
	if len(r.Invite) != sha256.Size || t.invites[string(r.Invite)] {
		return badLog("record %d: the invite was used before", r.Seq)
	}
	if err := checkKeys(r.EncKey, r.SigKey); err != nil {
		return err
	}
	for _, m := range t.Members {
		if bytes.Equal(m.EncKey, r.EncKey) || bytes.Equal(m.SigKey, r.SigKey) {
			return badLog("record %d: another member has these keys", r.Seq)
		}
	}
	access, err := t.accessList(r.Role, r.Access)
	if err != nil {
		return err
	}
	t.invites[string(r.Invite)] = true
	t.added[r.Account] = added{signer: keyFingerprint(t.Members[r.By].SigKey), invite: string(r.Invite)}
	t.Members[r.Account] = TeamMember{Account: r.Account, Role: r.Role, EmailTag: r.EmailTag, EncKey: r.EncKey, SigKey: r.SigKey, access: access}
	return nil
}

// accessList checks the access given along with a role. Admins get none: they have every vault anyway.
func (t *Team) accessList(role Role, list []VaultAccess) (map[string]Access, error) {
	if role == RoleAdmin && len(list) == 0 {
		return nil, nil
	}
	if role != RoleMember {
		return nil, badLog("bad role %q", role)
	}
	out := map[string]Access{}
	for _, a := range list {
		if _, ok := t.Vaults[a.Vault]; !ok || out[a.Vault] != AccessNone || (a.Access != AccessRead && a.Access != AccessWrite) {
			return nil, badLog("bad access")
		}
		out[a.Vault] = a.Access
	}
	return out, nil
}

func (t *Team) accessOf(account string) map[string]Access {
	out := make(map[string]Access, len(t.Vaults))
	for id := range t.Vaults {
		out[id] = t.Access(account, id)
	}
	return out
}

// markStale marks the vaults where m has less access than before.
func (t *Team) markStale(m TeamMember, before map[string]Access) {
	for id, a := range before {
		now := t.Access(m.Account, id)
		if a == AccessWrite && now != AccessWrite {
			t.writers[writerKey(id, m.Account)] = m.SigKey
		}
		if now < a {
			v := t.Vaults[id]
			v.Stale = true
			t.Vaults[id] = v
		}
	}
}

func (t *Team) drop(account string) {
	m, before := t.Members[account], t.accessOf(account)
	delete(t.Members, account)
	delete(t.added, account)
	t.markStale(m, before)
}

func signRecord(id *Identity, r TeamRecord) (SignedRecord, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return SignedRecord{}, err
	}
	sig, err := id.Sign(teamPurpose, teamMessage(body))
	return SignedRecord{Body: body, Sig: sig}, err
}

// NewTeam makes the first record of a team owned by account.
func NewTeam(id *Identity, account, email, name string, at int64) (SignedRecord, *Team, error) {
	s, err := signRecord(id, TeamRecord{V: teamV1, Seq: 1, At: at, By: account, Type: TeamCreate, Name: name,
		EmailTag: EmailTag(account, email), EncKey: id.EncryptionPublicKey(), SigKey: id.SigningPublicKey()})
	if err != nil {
		return s, nil, err
	}
	t, err := startTeam(s)
	return s, t, err
}

// Sign makes the next record: r with its type's fields set; the rest is filled in here. It returns the team after it,
// having checked the record the way everyone else will. If the server says another record came first, apply that one
// and sign again.
func (t *Team) Sign(id *Identity, account string, at int64, r TeamRecord) (SignedRecord, *Team, error) {
	h := t.Hash()
	r.V, r.Team, r.Seq, r.Prev, r.At, r.By = teamV1, t.ID, t.Seq()+1, h[:], at, account
	s, err := signRecord(id, r)
	if err != nil {
		return s, nil, err
	}
	n, err := t.Apply(s)
	return s, n, err
}
