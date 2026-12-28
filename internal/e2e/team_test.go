package e2e

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const at = int64(1_800_000_000)

const (
	vaultA = "vault-aaaaaaaa"
	vaultB = "vault-bbbbbbbb"
)

// person is an account with its keys.
type person struct {
	id    *Identity
	acct  string
	email string
}

func newPerson(t testing.TB, name string) person {
	t.Helper()
	id, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return person{id: id, acct: "acct-" + name, email: name + "@example.com"}
}

// world is a team: an owner, an admin, a writer and a reader of vault A, and vault B that neither member has.
type world struct {
	t                            testing.TB
	owner, admin, writer, reader person
	team                         *Team
	log                          []SignedRecord
	a, b                         KeyedVault
}

// add appends a record that must be accepted.
func (w *world) add(s SignedRecord, n *Team, err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
	w.team, w.log = n, append(w.log, s)
}

func (w *world) sign(p person, r TeamRecord) {
	w.t.Helper()
	w.add(w.team.Sign(p.id, p.acct, at, r))
}

func (w *world) invite(by, p person, role Role, access ...VaultAccess) InviteCode {
	w.t.Helper()
	in, err := w.team.NewInvite(by.id, by.acct, p.email, role, access, at+3600)
	if err != nil {
		w.t.Fatal(err)
	}
	w.add(w.team.Approve(by.id, by.acct, at, in, in.Code.Join(p.id, p.acct, p.email)))
	return in.Code
}

func newWorld(t testing.TB) *world {
	t.Helper()
	w := &world{t: t, owner: newPerson(t, "owner"), admin: newPerson(t, "admin"), writer: newPerson(t, "writer"), reader: newPerson(t, "reader")}
	w.add(NewTeam(w.owner.id, w.owner.acct, w.owner.email, "გუნდი", at))
	var err error
	if w.a, err = w.team.CreateVault(w.owner.id, w.owner.acct, at, vaultA, "Production"); err != nil {
		t.Fatal(err)
	}
	w.add(w.a.Record, w.a.Team, nil)
	if w.b, err = w.team.CreateVault(w.owner.id, w.owner.acct, at, vaultB, "Office"); err != nil {
		t.Fatal(err)
	}
	w.add(w.b.Record, w.b.Team, nil)
	w.invite(w.owner, w.admin, RoleAdmin)
	w.invite(w.admin, w.writer, RoleMember, VaultAccess{vaultA, AccessWrite})
	w.invite(w.admin, w.reader, RoleMember, VaultAccess{vaultA, AccessRead})
	return w
}

func TestTeamReplay(t *testing.T) {
	w := newWorld(t)
	got, err := ReplayTeam(w.team.ID, w.log)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "გუნდი" || got.Seq() != 6 || got.Hash() != w.team.Hash() || len(got.Members) != 4 {
		t.Fatalf("replayed %+v", got)
	}
	for _, tc := range []struct {
		p    person
		a, b Access
	}{{w.owner, AccessWrite, AccessWrite}, {w.admin, AccessWrite, AccessWrite}, {w.writer, AccessWrite, AccessNone}, {w.reader, AccessRead, AccessNone}, {newPerson(t, "stranger"), AccessNone, AccessNone}} {
		if a, b := got.Access(tc.p.acct, vaultA), got.Access(tc.p.acct, vaultB); a != tc.a || b != tc.b {
			t.Errorf("%s: %d, %d", tc.p.acct, a, b)
		}
	}
	if !got.Is(w.writer.acct, w.writer.id) || got.Is(w.writer.acct, w.reader.id) {
		t.Error("Is doesn't compare keys")
	}
	if m := got.Members[w.writer.acct]; !m.HasEmail(" Writer@Example.com") || m.HasEmail(w.reader.email) {
		t.Error("email tag")
	}
	for _, s := range w.log {
		if bytes.Contains(s.Body, []byte("@")) {
			t.Fatalf("an email address in the log: %s", s.Body)
		}
	}
}

// forge signs a record without checking it, as a hostile member's app could.
func forge(t testing.TB, p person, r TeamRecord) SignedRecord {
	t.Helper()
	s, err := signRecord(p.id, r)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// next fills in what a valid next record needs.
func (w *world) next(p person, r TeamRecord) TeamRecord {
	h := w.team.Hash()
	r.V, r.Team, r.Seq, r.Prev, r.At, r.By = teamV1, w.team.ID, w.team.Seq()+1, h[:], at, p.acct
	return r
}

func TestTeamLogTampering(t *testing.T) {
	w := newWorld(t)
	replay := func(log []SignedRecord) error { _, err := ReplayTeam(w.team.ID, log); return err }
	mustFail := func(name string, log []SignedRecord) {
		t.Helper()
		// A changed type can look like one from a newer TuxShell; the log is refused either way.
		if err := replay(log); !errors.Is(err, ErrTeamLog) && !errors.Is(err, ErrTeamNewer) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for i := range w.log {
		if i < len(w.log)-1 { // without the last one it's just an older log, see below
			mustFail("dropped record", slices.Delete(slices.Clone(w.log), i, i+1))
		}
		body, sig := slices.Clone(w.log), slices.Clone(w.log)
		b := slices.Clone(w.log[i].Body)
		b[len(b)/2] ^= 1
		body[i] = SignedRecord{Body: b, Sig: w.log[i].Sig}
		mustFail("changed body", body)
		g := slices.Clone(w.log[i].Sig)
		g[len(g)-1] ^= 1
		sig[i] = SignedRecord{Body: w.log[i].Body, Sig: g}
		mustFail("changed signature", sig)
	}
	swapped := slices.Clone(w.log)
	swapped[3], swapped[4] = swapped[4], swapped[3]
	mustFail("swapped records", swapped)
	mustFail("repeated record", append(slices.Clone(w.log), w.log[len(w.log)-1]))
	mustFail("empty", nil)

	other := newWorld(t)
	mustFail("another team", other.log)
	mustFail("a record of another team", append(slices.Clone(w.log), other.log[len(other.log)-1]))

	// A shorter log is valid by itself; the computer notices because it remembers the newest record.
	old, err := ReplayTeam(w.team.ID, w.log[:4])
	if err != nil {
		t.Fatal(err)
	}
	if old.Contains(w.team.Seq(), w.team.Hash()) || !w.team.Contains(old.Seq(), old.Hash()) {
		t.Error("Contains can't tell an older log")
	}
}

func TestTeamRights(t *testing.T) {
	w := newWorld(t)
	x := newPerson(t, "xavier")
	hash := bytes.Repeat([]byte{7}, 32)
	add := func(role Role) TeamRecord {
		return TeamRecord{Type: TeamAddMember, Account: x.acct, EmailTag: hash, EncKey: x.id.EncryptionPublicKey(),
			SigKey: x.id.SigningPublicKey(), Invite: hash, Role: role}
	}
	rotate := TeamRecord{Type: TeamRotateKey, Vault: vaultA, KeyGen: 2, KeyCheck: hash, VaultName: []byte("x")}
	all := []person{w.owner, w.admin, w.writer, w.reader, x}
	cases := newTeamCases(w.log)
	for _, tc := range []struct {
		name    string
		r       TeamRecord
		allowed []person
	}{
		{"rename", TeamRecord{Type: TeamRename, Name: "New"}, []person{w.owner, w.admin}},
		{"add a member", add(RoleMember), []person{w.owner, w.admin}},
		{"add an admin", add(RoleAdmin), []person{w.owner}},
		{"add an owner", add(RoleOwner), nil},
		{"make an admin", TeamRecord{Type: TeamSetRole, Account: w.writer.acct, Role: RoleAdmin}, []person{w.owner}},
		{"make an owner", TeamRecord{Type: TeamSetRole, Account: w.admin.acct, Role: RoleOwner}, nil},
		{"demote the admin", TeamRecord{Type: TeamSetRole, Account: w.admin.acct, Role: RoleMember}, []person{w.owner}},
		{"demote the owner", TeamRecord{Type: TeamSetRole, Account: w.owner.acct, Role: RoleMember}, nil},
		{"give access", TeamRecord{Type: TeamSetAccess, Account: w.reader.acct, Access: []VaultAccess{{vaultA, AccessWrite}}}, []person{w.owner, w.admin}},
		{"limit an admin", TeamRecord{Type: TeamSetAccess, Account: w.admin.acct, Access: []VaultAccess{{vaultA, AccessRead}}}, nil},
		{"access to an unknown vault", TeamRecord{Type: TeamSetAccess, Account: w.reader.acct, Access: []VaultAccess{{"vault-cccccccc", AccessRead}}}, nil},
		{"unknown access", TeamRecord{Type: TeamSetAccess, Account: w.reader.acct, Access: []VaultAccess{{vaultA, 3}}}, nil},
		{"remove a member", TeamRecord{Type: TeamRemove, Account: w.reader.acct}, []person{w.owner, w.admin}},
		{"remove the admin", TeamRecord{Type: TeamRemove, Account: w.admin.acct}, []person{w.owner}},
		{"remove the owner", TeamRecord{Type: TeamRemove, Account: w.owner.acct}, nil},
		{"leave", TeamRecord{Type: TeamLeave}, []person{w.admin, w.writer, w.reader}},
		{"transfer to the admin", TeamRecord{Type: TeamTransfer, Account: w.admin.acct}, []person{w.owner}},
		{"transfer to a member", TeamRecord{Type: TeamTransfer, Account: w.writer.acct}, nil},
		{"delete", TeamRecord{Type: TeamDelete}, []person{w.owner}},
		{"create a vault", TeamRecord{Type: TeamCreateVault, Vault: "vault-cccccccc", KeyGen: 1, KeyCheck: hash, VaultName: []byte("x")}, []person{w.owner, w.admin}},
		{"create a vault again", TeamRecord{Type: TeamCreateVault, Vault: vaultA, KeyGen: 1, KeyCheck: hash, VaultName: []byte("x")}, nil},
		{"rename a vault", TeamRecord{Type: TeamRenameVault, Vault: vaultA, VaultName: []byte("x")}, []person{w.owner, w.admin}},
		{"delete a vault", TeamRecord{Type: TeamDeleteVault, Vault: vaultA}, []person{w.owner, w.admin}},
		{"rotate", rotate, []person{w.owner, w.admin}},
		{"rotate, skipping a generation", TeamRecord{Type: TeamRotateKey, Vault: vaultA, KeyGen: 3, KeyCheck: hash, VaultName: []byte("x")}, nil},
		{"rotate to the same key", TeamRecord{Type: TeamRotateKey, Vault: vaultA, KeyGen: 2, KeyCheck: w.team.Vaults[vaultA].KeyCheck, VaultName: []byte("x")}, nil},
		{"create the team again", TeamRecord{Type: TeamCreate, Name: "x", EmailTag: hash, EncKey: x.id.EncryptionPublicKey(), SigKey: x.id.SigningPublicKey()}, nil},
	} {
		for _, p := range all {
			before := w.team.Seq()
			rec := forge(t, p, w.next(p, tc.r))
			_, err := w.team.Apply(rec)
			cases.add(tc.name+" by "+p.acct, rec.Body, err)
			want := slices.ContainsFunc(tc.allowed, func(a person) bool { return a.acct == p.acct })
			if (err == nil) != want {
				t.Errorf("%s by %s: %v, want allowed = %v", tc.name, p.acct, err, want)
			}
			if err != nil && !errors.Is(err, ErrTeamLog) {
				t.Errorf("%s by %s: %v", tc.name, p.acct, err)
			}
			if w.team.Seq() != before || w.team.Access(w.reader.acct, vaultA) != AccessRead || len(w.team.Members) != 4 {
				t.Fatalf("%s by %s changed the team it was applied to", tc.name, p.acct)
			}
		}
	}

	cases.write(t, "team-rights.json")

	// Signed by one, in the name of another.
	r := w.next(w.owner, TeamRecord{Type: TeamDelete})
	if _, err := w.team.Apply(forge(t, w.admin, r)); !errors.Is(err, ErrTeamLog) {
		t.Errorf("an admin signed as the owner: %v", err)
	}
	// Taking another member's keys.
	r = w.next(w.owner, add(RoleMember))
	r.SigKey = w.writer.id.SigningPublicKey()
	if _, err := w.team.Apply(forge(t, w.owner, r)); !errors.Is(err, ErrTeamLog) {
		t.Errorf("two members with one key: %v", err)
	}
}

func TestTeamRecordForm(t *testing.T) {
	w := newWorld(t)
	good := w.next(w.owner, TeamRecord{Type: TeamRename, Name: "New"})
	raw := func(body string) error {
		t.Helper()
		sig, err := w.owner.id.Sign(teamPurpose, teamMessage([]byte(body)))
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.team.Apply(SignedRecord{Body: []byte(body), Sig: sig})
		return err
	}
	cases := newTeamCases(w.log)
	b, _ := json.Marshal(good)
	body := string(b)
	if err := raw(body); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{
		"unknown field":            strings.Replace(body, `{`, `{"x":1,`, 1),
		"field twice":              strings.Replace(body, `"name":"New"`, `"name":"Old","name":"New"`, 1),
		"other case":               strings.Replace(body, `"name"`, `"Name"`, 1),
		"space":                    strings.Replace(body, `,`, `, `, 1),
		"field of another type":    strings.Replace(body, `"name":"New"`, `"name":"New","account":"acct-admin"`, 1),
		"name with a newline":      strings.Replace(body, `New`, `a\nb`, 1),
		"name that turns the text": strings.Replace(body, `New`, "a\u202eb", 1),
		"no name":                  strings.Replace(body, `,"name":"New"`, ``, 1),
		"long name":                strings.Replace(body, `New`, strings.Repeat("n", 61), 1),
		"trailing data":            body + "{}",
		"not JSON":                 "x",
		"huge":                     body + strings.Repeat(" ", maxTeamRecord),
		"half a character":         strings.Replace(body, `New`, `a\ud800`, 1),
		"number with a point":      strings.Replace(body, `"v":1`, `"v":1.0`, 1),
		"unescaped sign":           strings.Replace(body, `New`, `a&b`, 1),
		"needless escape":          strings.Replace(body, `New`, `\u004eew`, 1),
		"space at the end":         strings.Replace(body, `New`, `New `, 1),
		"empty field":              strings.Replace(body, `"name":"New"`, `"name":"New","account":""`, 1),
		"null field":               strings.Replace(body, `"name":"New"`, `"name":"New","account":null`, 1),
	} {
		err := raw(s)
		cases.add(name, []byte(s), err)
		if !errors.Is(err, ErrTeamLog) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, n := range map[string]string{"signs": "<R&D> \"x\" \\ /", "Georgian": "გუნდი №1", "emoji": "Ops 🚀", "60 letters": strings.Repeat("ა", 60),
		"other spaces": "a\u00a0b\u3000c", "\ufffd": "a\ufffdb"} {
		b, _ := json.Marshal(w.next(w.owner, TeamRecord{Type: TeamRename, Name: n}))
		err := raw(string(b))
		cases.add("name with "+name, b, err)
		if err != nil {
			t.Errorf("name with %s: %v", name, err)
		}
	}
	cases.write(t, "team-form.json")
	for name, s := range map[string]string{
		"newer format": strings.Replace(body, `"v":1`, `"v":2`, 1),
		"newer type":   strings.Replace(body, `"type":"rename"`, `"type":"set color"`, 1),
	} {
		if err := raw(s); !errors.Is(err, ErrTeamNewer) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStaleVaults(t *testing.T) {
	type change struct {
		by person
		r  TeamRecord
	}
	for name, tc := range map[string]struct {
		do   func(w *world) change
		a, b bool
	}{
		"remove a reader": {func(w *world) change { return change{w.admin, TeamRecord{Type: TeamRemove, Account: w.reader.acct}} }, true, false},
		"a writer leaves": {func(w *world) change { return change{w.writer, TeamRecord{Type: TeamLeave}} }, true, false},
		"remove an admin": {func(w *world) change { return change{w.owner, TeamRecord{Type: TeamRemove, Account: w.admin.acct}} }, true, true},
		"write to read": {func(w *world) change {
			return change{w.admin, TeamRecord{Type: TeamSetAccess, Account: w.writer.acct, Access: []VaultAccess{{vaultA, AccessRead}}}}
		}, true, false},
		"read to none": {func(w *world) change {
			return change{w.admin, TeamRecord{Type: TeamSetAccess, Account: w.reader.acct, Access: []VaultAccess{{vaultA, AccessNone}}}}
		}, true, false},
		"read to write": {func(w *world) change {
			return change{w.admin, TeamRecord{Type: TeamSetAccess, Account: w.reader.acct, Access: []VaultAccess{{vaultA, AccessWrite}}}}
		}, false, false},
		"admin to writer of A": {func(w *world) change {
			return change{w.owner, TeamRecord{Type: TeamSetRole, Account: w.admin.acct, Role: RoleMember, Access: []VaultAccess{{vaultA, AccessWrite}}}}
		}, false, true},
		"member to admin": {func(w *world) change {
			return change{w.owner, TeamRecord{Type: TeamSetRole, Account: w.reader.acct, Role: RoleAdmin}}
		}, false, false},
		"transfer": {func(w *world) change { return change{w.owner, TeamRecord{Type: TeamTransfer, Account: w.admin.acct}} }, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			c := tc.do(w)
			w.sign(c.by, c.r)
			if a, b := w.team.Vaults[vaultA].Stale, w.team.Vaults[vaultB].Stale; a != tc.a || b != tc.b {
				t.Fatalf("stale: A %v, B %v; want %v, %v", a, b, tc.a, tc.b)
			}
		})
	}
}

func TestDeletedTeam(t *testing.T) {
	w := newWorld(t)
	w.sign(w.owner, TeamRecord{Type: TeamDelete})
	if w.team.Access(w.owner.acct, vaultA) != AccessNone {
		t.Error("access to a deleted team")
	}
	if _, _, err := w.team.Sign(w.owner.id, w.owner.acct, at, TeamRecord{Type: TeamRename, Name: "Back"}); !errors.Is(err, ErrTeamLog) {
		t.Errorf("a record after the deletion: %v", err)
	}
}

func TestTeamVaultKeys(t *testing.T) {
	w := newWorld(t)
	if len(w.a.Wrapped) != 1 { // only the owner was there
		t.Fatalf("wrapped for %d members", len(w.a.Wrapped))
	}
	wrapped, err := w.team.WrapFor(w.reader.acct, vaultA, w.a.Key)
	if err != nil {
		t.Fatal(err)
	}
	if k, err := w.team.OpenVaultKey(w.reader.id, vaultA, wrapped); err != nil || k != w.a.Key {
		t.Fatalf("open: %v", err)
	}
	if name, err := w.team.OpenVaultName(vaultA, w.a.Key); err != nil || name != "Production" {
		t.Fatalf("name %q, %v", name, err)
	}
	if _, err := w.team.WrapFor(w.reader.acct, vaultB, w.b.Key); err == nil {
		t.Error("wrapped a key for someone without access")
	}
	if _, err := w.team.WrapFor(w.reader.acct, vaultA, w.b.Key); err == nil {
		t.Error("wrapped the wrong key")
	}
	// The server can wrap a key of its own for anyone; the log says it's the wrong one.
	own, _ := NewVaultKey()
	fake, err := WrapVaultKey(w.reader.id.EncryptionPublicKey(), vaultA, 1, own)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.team.OpenVaultKey(w.reader.id, vaultA, fake); !errors.Is(err, ErrDecrypt) {
		t.Errorf("took the server's key: %v", err)
	}
	if _, err := w.team.OpenVaultKey(w.writer.id, vaultA, wrapped); !errors.Is(err, ErrDecrypt) {
		t.Errorf("opened a key wrapped for someone else: %v", err)
	}
}

func TestRotation(t *testing.T) {
	w := newWorld(t)
	oldWrap, err := w.team.WrapFor(w.writer.acct, vaultA, w.a.Key)
	if err != nil {
		t.Fatal(err)
	}
	ref := ItemRef{VaultID: vaultA, ItemID: "item", Version: 3, KeyGen: 1}
	w.sign(w.admin, TeamRecord{Type: TeamRemove, Account: w.reader.acct})
	next, _ := NewVaultKey()
	rot, err := w.team.RotateVaultKey(w.admin.id, w.admin.acct, at, vaultA, w.a.Key, next)
	if err != nil {
		t.Fatal(err)
	}
	if rot.KeyGen != 2 || rot.Key == w.a.Key || rot.Team.Vaults[vaultA].Stale {
		t.Fatalf("rotation %+v", rot.Team.Vaults[vaultA])
	}
	for _, p := range []person{w.owner, w.admin, w.writer} {
		if k, err := rot.Team.OpenVaultKey(p.id, vaultA, rot.Wrapped[p.acct]); err != nil || k != rot.Key {
			t.Errorf("%s: %v", p.acct, err)
		}
	}
	if _, ok := rot.Wrapped[w.reader.acct]; ok || len(rot.Wrapped) != 3 {
		t.Fatal("the new key was wrapped for the removed member")
	}
	if name, err := rot.Team.OpenVaultName(vaultA, rot.Key); err != nil || name != "Production" {
		t.Fatalf("name %q, %v", name, err)
	}
	if _, err := rot.Team.OpenVaultKey(w.writer.id, vaultA, oldWrap); !errors.Is(err, ErrDecrypt) {
		t.Errorf("the old key still counts: %v", err)
	}
	// The removed member still has the old key. Nothing sealed with it is taken anymore, whoever signed it.
	old, err := SealTeamItem(w.team.ID, w.writer.id, w.writer.acct, w.a.Key, ref, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := rot.Team.OpenItem(w.a.Key, ref, old); !errors.Is(err, ErrDecrypt) {
		t.Errorf("an item with the old key: %v", err)
	}

	// Two admins rotate at once: the second record doesn't follow the first, and is made again.
	second, err := w.team.RotateVaultKey(w.owner.id, w.owner.acct, at, vaultA, w.a.Key, next)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rot.Team.Apply(second.Record); !errors.Is(err, ErrTeamLog) {
		t.Errorf("both rotations went in: %v", err)
	}
	if _, err := rot.Team.RotateVaultKey(w.owner.id, w.owner.acct, at, vaultA, w.a.Key, next); err == nil {
		t.Error("rotated from the old key")
	}
	if _, err := w.team.RotateVaultKey(w.writer.id, w.writer.acct, at, vaultA, w.a.Key, next); !errors.Is(err, ErrTeamLog) {
		t.Errorf("a member rotated: %v", err)
	}
}

// The admin who rotates can open what former writers left, and nothing else.
func TestLeftItems(t *testing.T) {
	w := newWorld(t)
	ref := ItemRef{VaultID: vaultA, ItemID: "item", Version: 3, KeyGen: 1}
	seal := func(p person) []byte {
		t.Helper()
		s, err := SealTeamItem(w.team.ID, p.id, p.acct, w.a.Key, ref, []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	left := seal(w.writer)
	if _, _, err := w.team.OpenLeftItem(w.a.Key, ref, seal(w.reader)); !errors.Is(err, ErrNotWriter) {
		t.Errorf("an item by a reader: %v", err)
	}
	_, demoted, err := w.team.Sign(w.admin.id, w.admin.acct, at, TeamRecord{Type: TeamSetAccess, Account: w.writer.acct, Access: []VaultAccess{{Vault: vaultA, Access: AccessRead}}})
	if err != nil {
		t.Fatal(err)
	}
	w.sign(w.admin, TeamRecord{Type: TeamRemove, Account: w.writer.acct})
	for _, team := range []*Team{demoted, w.team} {
		if _, _, err := team.OpenItem(w.a.Key, ref, left); !errors.Is(err, ErrNotWriter) {
			t.Errorf("used without a rotation: %v", err)
		}
		if p, a, err := team.OpenLeftItem(w.a.Key, ref, left); err != nil || string(p) != "x" || a != w.writer.acct {
			t.Errorf("left item: %q %q %v", p, a, err)
		}
		// Signed by somebody else in the former writer's name.
		forged, _ := SealTeamItem(w.team.ID, w.reader.id, w.writer.acct, w.a.Key, ref, []byte("x"))
		if _, _, err := team.OpenLeftItem(w.a.Key, ref, forged); err == nil {
			t.Error("took a forged item")
		}
	}
}

func TestTeamItems(t *testing.T) {
	w := newWorld(t)
	ref := ItemRef{VaultID: vaultA, ItemID: "item-1", Version: 1, KeyGen: 1}
	seal := func(p person, author string, ref ItemRef) []byte {
		t.Helper()
		s, err := SealTeamItem(w.team.ID, p.id, author, w.a.Key, ref, []byte("hello"))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	good := seal(w.writer, w.writer.acct, ref)
	if pt, author, err := w.team.OpenItem(w.a.Key, ref, good); err != nil || string(pt) != "hello" || author != w.writer.acct {
		t.Fatalf("%q by %q, %v", pt, author, err)
	}
	if _, _, err := w.team.OpenItem(w.a.Key, ref, seal(w.reader, w.reader.acct, ref)); !errors.Is(err, ErrNotWriter) {
		t.Errorf("a read-only member wrote: %v", err)
	}
	if _, _, err := w.team.OpenItem(w.a.Key, ref, seal(w.reader, w.writer.acct, ref)); !errors.Is(err, ErrSignature) {
		t.Errorf("a read-only member wrote as another: %v", err)
	}
	// A reader has the vault key, so they can move a writer's signed item inside a new encryption.
	inner, err := OpenItem(w.a.Key, ref, good)
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]ItemRef{
		"another item":  {VaultID: vaultA, ItemID: "item-2", Version: 1, KeyGen: 1},
		"newer version": {VaultID: vaultA, ItemID: "item-1", Version: 9, KeyGen: 1},
	} {
		moved, err := SealItem(w.a.Key, r, inner)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := w.team.OpenItem(w.a.Key, r, moved); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	inB := ItemRef{VaultID: vaultB, ItemID: "item-1", Version: 1, KeyGen: 1}
	moved, err := SealItem(w.b.Key, inB, inner)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.team.OpenItem(w.b.Key, inB, moved); !errors.Is(err, ErrNotWriter) {
		t.Errorf("an item moved to another vault: %v", err)
	}
	// By an admin, who can write to both.
	adminItem, _ := OpenItem(w.a.Key, ref, seal(w.admin, w.admin.acct, ref))
	moved, _ = SealItem(w.b.Key, inB, adminItem)
	if _, _, err := w.team.OpenItem(w.b.Key, inB, moved); !errors.Is(err, ErrSignature) {
		t.Errorf("an admin's item moved to another vault: %v", err)
	}
	// A plain item, as in a personal vault, has no author.
	for _, in := range [][]byte{[]byte("hello"), {}, {1}, {1, 200}, append([]byte{2}, inner[1:]...)} {
		s, err := SealItem(w.a.Key, ref, in)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := w.team.OpenItem(w.a.Key, ref, s); !errors.Is(err, ErrDecrypt) {
			t.Errorf("% x: %v", in[:min(4, len(in))], err)
		}
	}
	// After the writer is removed nothing by them counts, whatever date or version they put on it.
	w.sign(w.admin, TeamRecord{Type: TeamRemove, Account: w.writer.acct})
	if _, _, err := w.team.OpenItem(w.a.Key, ref, good); !errors.Is(err, ErrNotWriter) {
		t.Errorf("an item by a removed member: %v", err)
	}
}

func TestTeamHead(t *testing.T) {
	w := newWorld(t)
	vh := VaultHead{VaultID: vaultA, SignerID: w.writer.acct, Seq: 5}
	h, sig, err := w.team.SignHead(w.writer.id, vh)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.team.CheckHead(h, sig); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.team.SignHead(w.reader.id, VaultHead{VaultID: vaultA, SignerID: w.reader.acct}); !errors.Is(err, ErrNotWriter) {
		t.Errorf("a reader signed a head: %v", err)
	}
	for name, change := range map[string]func(*TeamHead){
		"seq": func(h *TeamHead) { h.Seq++ }, "digest": func(h *TeamHead) { h.Digest[0]++ }, "vault": func(h *TeamHead) { h.VaultID = vaultB },
		"log seq": func(h *TeamHead) { h.LogSeq-- }, "log hash": func(h *TeamHead) { h.LogHash[0]++ },
	} {
		bad := h
		change(&bad)
		if err := w.team.CheckHead(bad, sig); !errors.Is(err, ErrSignature) {
			t.Errorf("changed %s: %v", name, err)
		}
	}

	// The server shows the owner a log without the newest record.
	behind := w.team
	w.sign(w.admin, TeamRecord{Type: TeamRename, Name: "Admin's name"})
	h, sig, err = w.team.SignHead(w.writer.id, vh)
	if err != nil {
		t.Fatal(err)
	}
	if err := behind.CheckHead(h, sig); !errors.Is(err, ErrLogBehind) {
		t.Errorf("held back log: %v", err)
	}
	// Or another record in its place.
	_, fork, err := behind.Sign(w.owner.id, w.owner.acct, at, TeamRecord{Type: TeamRename, Name: "Owner's name"})
	if err != nil {
		t.Fatal(err)
	}
	if err := fork.CheckHead(h, sig); !errors.Is(err, ErrLogForked) {
		t.Errorf("forked log: %v", err)
	}
	w.sign(w.admin, TeamRecord{Type: TeamSetAccess, Account: w.writer.acct, Access: []VaultAccess{{vaultA, AccessRead}}})
	if err := w.team.CheckHead(h, sig); !errors.Is(err, ErrNotWriter) {
		t.Errorf("head by someone who lost write access: %v", err)
	}
}

func TestInvite(t *testing.T) {
	w := newWorld(t)
	x, thief := newPerson(t, "xavier"), newPerson(t, "thief")
	access := []VaultAccess{{vaultA, AccessRead}}
	in, err := w.team.NewInvite(w.admin.id, w.admin.acct, " Xavier@Example.com ", RoleMember, access, at+3600)
	if err != nil {
		t.Fatal(err)
	}
	text := in.Code.String()
	code, err := ParseInviteCode(" " + strings.ToLower(text) + "\n")
	if err != nil || code != in.Code || code.TeamID() != w.team.ID {
		t.Fatalf("parse %q: %v", text, err)
	}
	for i := len("TSI1-"); i < len(text); i += 7 {
		if text[i] == '-' {
			continue
		}
		c := byte('A')
		if text[i] == c {
			c = 'B'
		}
		if _, err := ParseInviteCode(text[:i] + string(c) + text[i+1:]); !errors.Is(err, ErrInviteTypo) {
			t.Errorf("typo at %d: %v", i, err)
		}
	}
	if _, err := ParseInviteCode(text[:len(text)-5]); !errors.Is(err, ErrInviteTypo) {
		t.Errorf("cut short: %v", err)
	}
	if bytes.Contains(code.ID(), code.Secret[:8]) || bytes.Equal(code.ID(), code.derive("mac")) {
		t.Fatal("the invite id gives the code away")
	}

	req := code.Join(x.id, x.acct, x.email)
	for name, bad := range map[string]func(*JoinRequest){
		"the server's keys":            func(r *JoinRequest) { r.EncKey = thief.id.EncryptionPublicKey() },
		"other signing key":            func(r *JoinRequest) { r.SigKey = thief.id.SigningPublicKey() },
		"other account":                func(r *JoinRequest) { r.Account = thief.acct },
		"other email":                  func(r *JoinRequest) { r.Email = thief.email },
		"no MAC":                       func(r *JoinRequest) { r.MAC = nil },
		"the code but not the address": func(r *JoinRequest) { *r = code.Join(thief.id, thief.acct, thief.email) },
	} {
		r := req
		bad(&r)
		if _, _, err := w.team.Approve(w.admin.id, w.admin.acct, at, in, r); !errors.Is(err, ErrInvite) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := in.Check(req, in.Expires+1); err == nil {
		t.Error("an expired invite works")
	}
	if _, _, err := w.team.Approve(w.owner.id, w.owner.acct, at, in, req); !errors.Is(err, ErrInvite) {
		t.Errorf("approved by someone else: %v", err)
	}
	if a, b := in.Code.SafetyCode(req), code.SafetyCode(code.Join(x.id, x.acct, x.email)); a != b || len(a) != 24 {
		t.Errorf("safety codes %q, %q", a, b)
	}
	if code.SafetyCode(req) == code.SafetyCode(code.Join(thief.id, x.acct, x.email)) {
		t.Error("the safety code doesn't show other keys")
	}

	before := w.team
	w.add(w.team.Approve(w.admin.id, w.admin.acct, at, in, req))
	if err := w.team.CheckJoined(code, x.id, x.acct); err != nil {
		t.Fatal(err)
	}
	if w.team.Access(x.acct, vaultA) != AccessRead || !w.team.Members[x.acct].HasEmail(x.email) {
		t.Fatalf("joined as %+v", w.team.Members[x.acct])
	}
	// Someone else signed them in (a former admin and the server, on a log of their own).
	forged := forge(t, w.owner, func() TeamRecord {
		h := before.Hash()
		return TeamRecord{V: 1, Team: before.ID, Seq: before.Seq() + 1, Prev: h[:], At: at, By: w.owner.acct, Type: TeamAddMember, Account: x.acct,
			EmailTag: EmailTag(x.acct, x.email), EncKey: req.EncKey, SigKey: req.SigKey, Invite: code.tag(), Role: RoleMember}
	}())
	other, err := before.Apply(forged)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.CheckJoined(code, x.id, x.acct); !errors.Is(err, ErrInvite) {
		t.Errorf("signed in by another admin: %v", err)
	}

	// Once only, also after leaving.
	w.sign(x, TeamRecord{Type: TeamLeave})
	if _, _, err := w.team.Approve(w.admin.id, w.admin.acct, at, in, req); !errors.Is(err, ErrTeamLog) {
		t.Errorf("the invite worked twice: %v", err)
	}
	if _, err := w.team.NewInvite(w.admin.id, w.admin.acct, x.email, RoleAdmin, nil, at); !errors.Is(err, ErrTeamLog) {
		t.Errorf("an admin invited an admin: %v", err)
	}
	if _, err := w.team.NewInvite(w.writer.id, w.writer.acct, x.email, RoleMember, nil, at); !errors.Is(err, ErrTeamLog) {
		t.Errorf("a member invited someone: %v", err)
	}
}

func TestInviteNote(t *testing.T) {
	w := newWorld(t)
	in, err := w.team.NewInvite(w.admin.id, w.admin.acct, "x@example.com", RoleMember, []VaultAccess{{vaultA, AccessRead}}, at+3600)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := SealInvite(w.admin.id, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenInvite(w.admin.id, w.team.ID, sealed)
	if err != nil || got.Code != in.Code || got.Email != in.Email || !slices.Equal(got.Access, in.Access) || got.Expires != in.Expires {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := OpenInvite(w.owner.id, w.team.ID, sealed); !errors.Is(err, ErrDecrypt) {
		t.Errorf("another admin opened it: %v", err)
	}
	if _, err := OpenInvite(w.admin.id, "another-team", sealed); !errors.Is(err, ErrDecrypt) {
		t.Errorf("opened for another team: %v", err)
	}
	// The server makes up an invite with a code it knows, encrypted to the admin's public key.
	mallory := newPerson(t, "mallory")
	fake, err := SealInvite(&Identity{enc: w.admin.id.enc, sig: mallory.id.sig}, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenInvite(w.admin.id, w.team.ID, fake); !errors.Is(err, ErrSignature) {
		t.Errorf("took a made-up invite: %v", err)
	}
}

// A long log has to replay fast enough for every start of the app.
func TestReplaySpeed(t *testing.T) {
	w := newWorld(t)
	for range 200 {
		w.sign(w.owner, TeamRecord{Type: TeamRename, Name: "x"})
	}
	start := time.Now()
	if _, err := ReplayTeam(w.team.ID, w.log); err != nil {
		t.Fatal(err)
	}
	d := time.Since(start)
	t.Logf("%d records in %v", len(w.log), d)
	if d > 5*time.Second {
		t.Fatalf("%d records took %v", len(w.log), d)
	}
}

func FuzzTeamRecord(f *testing.F) {
	w := newWorld(f)
	for _, s := range w.log {
		f.Add(s.Body)
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		r, err := parseRecord(body)
		if err != nil {
			return
		}
		if again, err := json.Marshal(r); err != nil || !bytes.Equal(again, body) {
			t.Fatalf("read %q as %q", body, again)
		}
		for _, p := range []person{w.owner, w.reader} { // whatever it says, it must not crash
			_ = w.team.clone().change(w.team.Members[p.acct], r)
		}
	})
}

func FuzzInviteCode(f *testing.F) {
	f.Add(InviteCode{}.String())
	f.Fuzz(func(t *testing.T, s string) {
		if c, err := ParseInviteCode(s); err == nil {
			if again, err := ParseInviteCode(c.String()); err != nil || again != c {
				t.Fatalf("%q doesn't survive a round trip", s)
			}
		}
	})
}

// teamVector is a team made once and kept in testdata. If it stops checking out, the format changed and existing
// teams would break: add a new version instead.
type teamVector struct {
	Note     string // one line of JSON, so the note covers all of it for the secret scan
	Identity []byte // seeds, as in SealIdentity
	Team     string
	Log      []SignedRecord
	Hash     string // of the newest record
	Key      []byte
	Wrapped  []byte
	Item     []byte // item-1, version 1
	Head     TeamHead
	HeadSig  []byte
	Code     string
	InviteID string
	Request  JoinRequest
	Safety   string
}

func (v teamVector) owner(t *testing.T) *Identity {
	t.Helper()
	k, err := kem().NewPrivateKey(v.Identity[:32])
	if err != nil {
		t.Fatal(err)
	}
	s, err := signerFromSeeds(v.Identity[32:64], v.Identity[64:])
	if err != nil {
		t.Fatal(err)
	}
	return &Identity{enc: k, sig: s}
}

var vectorRef = ItemRef{VaultID: vaultA, ItemID: "item-1", Version: 1, KeyGen: 1}

func TestTeamVector(t *testing.T) {
	path := filepath.Join("testdata", "team-v1.json")
	if os.Getenv("NEW_TEAM_VECTOR") != "" {
		writeTeamVector(t, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v teamVector
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	id := v.owner(t)
	team, err := ReplayTeam(v.Team, v.Log)
	if err != nil {
		t.Fatal(err)
	}
	if h := team.Hash(); hex.EncodeToString(h[:]) != v.Hash || team.Name != "<Ops> & გუნდი" || len(team.Members) != 2 {
		t.Fatalf("replayed %+v", team)
	}
	key, err := team.OpenVaultKey(id, vaultA, v.Wrapped)
	if err != nil || !bytes.Equal(key[:], v.Key) {
		t.Fatalf("vault key: %v", err)
	}
	if name, err := team.OpenVaultName(vaultA, key); err != nil || name != "Production" {
		t.Fatalf("vault name %q, %v", name, err)
	}
	if pt, author, err := team.OpenItem(key, vectorRef, v.Item); err != nil || string(pt) != "hello" || author != "acct-owner" {
		t.Fatalf("item %q by %q, %v", pt, author, err)
	}
	if err := team.CheckHead(v.Head, v.HeadSig); err != nil {
		t.Fatal(err)
	}
	c, err := ParseInviteCode(v.Code)
	if err != nil || hex.EncodeToString(c.ID()) != v.InviteID || !bytes.Equal(c.mac(v.Request), v.Request.MAC) || c.SafetyCode(v.Request) != v.Safety {
		t.Fatalf("invite: %v", err)
	}
	if !bytes.Equal(team.Members[v.Request.Account].SigKey, v.Request.SigKey) || !team.invites[string(c.tag())] {
		t.Fatal("the member didn't come in with this invite")
	}
}

func writeTeamVector(t *testing.T, path string) {
	t.Helper()
	owner, member := newPerson(t, "owner"), newPerson(t, "member")
	enc, err := owner.id.enc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	ed, ml := owner.id.sig.seeds()
	w := &world{t: t}
	w.add(NewTeam(owner.id, owner.acct, owner.email, "<Ops> & გუნდი", at))
	kv, err := w.team.CreateVault(owner.id, owner.acct, at, vaultA, "Production")
	if err != nil {
		t.Fatal(err)
	}
	w.add(kv.Record, kv.Team, nil)
	c := w.invite(owner, member, RoleMember, VaultAccess{vaultA, AccessRead})
	v := teamVector{Note: "Made-up keys, only for this test. gitleaks:allow", Identity: slices.Concat(enc, ed, ml), Team: w.team.ID, Log: w.log, Key: kv.Key[:], Wrapped: kv.Wrapped[owner.acct],
		Code: c.String(), InviteID: hex.EncodeToString(c.ID()), Request: c.Join(member.id, member.acct, member.email)}
	h := w.team.Hash()
	v.Hash, v.Safety = hex.EncodeToString(h[:]), c.SafetyCode(v.Request)
	if v.Item, err = SealTeamItem(w.team.ID, owner.id, owner.acct, kv.Key, vectorRef, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if v.Head, v.HeadSig, err = w.team.SignHead(owner.id, VaultHead{VaultID: vaultA, SignerID: owner.acct, Seq: 1}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// teamCases are records with the verdict of this package, for the server's tests: it has its own copy of the rules, and
// must never take a record that the apps refuse (that would stop the team for good). TEAM_CASES names the folder.
type teamCases struct {
	Log   []SignedRecord
	Cases []teamCase
}

type teamCase struct {
	Name string
	Body []byte
	OK   bool
}

func newTeamCases(log []SignedRecord) *teamCases { return &teamCases{Log: slices.Clone(log)} }

func (c *teamCases) add(name string, body []byte, err error) {
	if len(body) < maxTeamRecord {
		c.Cases = append(c.Cases, teamCase{name, body, err == nil})
	}
}

func (c *teamCases) write(t *testing.T, name string) {
	t.Helper()
	dir := os.Getenv("TEAM_CASES")
	if dir == "" {
		return
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}
