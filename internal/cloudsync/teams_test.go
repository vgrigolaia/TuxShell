package cloudsync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// e2eTeamID is the id of the team a first record makes: its hash.
func e2eTeamID(r e2e.SignedRecord) string {
	const label = "tuxshell-sync v1 team record hash"
	b := binary.BigEndian.AppendUint32([]byte(label), uint32(len(r.Body)))
	h := sha256.Sum256(append(b, r.Body...))
	return b64.EncodeToString(h[:])
}

// person is one computer of someone who uses teams.
type person struct {
	*install
	store *hosts.TeamStore
	teams *TeamService
	email string
}

// world is a service to test against: the fake, or a real one.
type world struct {
	url  string
	fake *fakeServer
	code func(email string) string // the verification code, nil if not needed
}

func (w world) computer(t *testing.T, email string) *person {
	t.Helper()
	p := &person{install: newInstall(t, &memKeyring{m: map[string]string{}}), email: email}
	var err error
	if p.store, err = hosts.OpenTeams(filepath.Join(p.dir, "teams.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.svc.bg.Wait(); _ = p.store.Close() })
	p.svc.local = AppLocal{Store: p.install.store, Teams: p.store}
	UseTeams(p.svc, p.store)
	p.teams = NewTeamService(p.svc)
	return p
}

func (w world) signUp(t *testing.T, name string) *person {
	t.Helper()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	p := w.computer(t, name+"-"+hex.EncodeToString(b)+"@example.com")
	if err := p.svc.SignUp(t.Context(), w.url, p.email, testPass); err != nil {
		t.Fatal(err)
	}
	p.svc.bg.Wait()
	if w.code != nil {
		if err := p.svc.VerifyEmail(t.Context(), w.code(p.email)); err != nil {
			t.Fatal(err)
		}
	}
	p.sync(t)
	return p
}

// second is another computer of the same account.
func (w world) second(t *testing.T, p *person) *person {
	t.Helper()
	q := w.computer(t, p.email)
	if err := q.svc.SignIn(t.Context(), w.url, p.email, testPass, p.svc.saved.SecretKey); err != nil {
		t.Fatal(err)
	}
	q.sync(t)
	return q
}

func (p *person) sync(t *testing.T) {
	t.Helper()
	p.svc.bg.Wait()
	if err := p.svc.SyncNow(context.Background()); err != nil {
		t.Fatalf("%s: %v", p.email, err)
	}
	v := p.teams.List()
	if v.Error != "" {
		t.Fatalf("%s: %s", p.email, v.Error)
	}
	for _, x := range v.Teams {
		for _, y := range x.Vaults {
			if y.LastError != "" {
				t.Fatalf("%s: vault %s: %s", p.email, y.Name, y.LastError)
			}
		}
	}
}

func (p *person) only(t *testing.T) TeamView {
	t.Helper()
	v := p.teams.List()
	if len(v.Teams) != 1 || v.Teams[0].Error != "" {
		t.Fatalf("%s: teams %+v", p.email, v)
	}
	return v.Teams[0]
}

func (p *person) member(t *testing.T, email string) TeamMemberView {
	t.Helper()
	for _, m := range p.only(t).Members {
		if m.Email == email {
			return m
		}
	}
	t.Fatalf("%s isn't in the team", email)
	return TeamMemberView{}
}

func (p *person) hosts(t *testing.T, vault string) string {
	t.Helper()
	list, err := p.store.List(vault)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range list {
		out = append(out, h.Name+"="+h.Hostname)
	}
	return strings.Join(out, " ")
}

func (p *person) save(t *testing.T, vault string, id int64, name, addr string) int64 {
	t.Helper()
	id, _, err := p.store.SaveShared(vault, id, hosts.SharedHost{Name: name, Hostname: addr})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// admit invites, joins and approves q. Both must see the same safety code.
func (p *person) admit(t *testing.T, q *person, role string, access map[string]int) {
	t.Helper()
	ctx := t.Context()
	team := p.only(t).ID
	code, err := p.teams.Invite(ctx, team, strings.ToUpper(q.email), role, access)
	must(t, err)
	w, err := q.teams.Join(ctx, code)
	must(t, err)
	q.svc.bg.Wait()
	if v := q.teams.List(); len(v.Waiting) != 1 || v.Waiting[0].SafetyCode != w.SafetyCode {
		t.Fatalf("waiting: %+v", v)
	}
	list, err := p.teams.Invites(ctx, team)
	must(t, err)
	if len(list) != 1 || !list[0].Mine || !list[0].Asked || list[0].Problem != "" || list[0].SafetyCode != w.SafetyCode || list[0].Role != role {
		t.Fatalf("invites: %+v", list)
	}
	if err := p.teams.Approve(ctx, team, list[0].ID, "0000 0000 0000 0000 0000"); err == nil {
		t.Fatal("approved another request than the one shown")
	}
	must(t, p.teams.Approve(ctx, team, list[0].ID, w.SafetyCode))
	q.sync(t)
}

func fakeWorld(t *testing.T) world {
	f, srv := newFake(t)
	return world{url: srv.URL, fake: f}
}

func TestTeamFlow(t *testing.T) { teamFlow(t, fakeWorld(t)) }

// TestRealTeams runs the same flow against a running sync service; see TestRealServer.
func TestRealTeams(t *testing.T) {
	url, logPath := os.Getenv("TUXSHELL_SYNC_URL"), os.Getenv("TUXSHELL_SYNC_DEVLOG")
	if url == "" || logPath == "" {
		t.Skip("TUXSHELL_SYNC_URL and TUXSHELL_SYNC_DEVLOG not set")
	}
	teamFlow(t, world{url: url, code: func(email string) string { return devCode(t, logPath, email) }})
}

func teamFlow(t *testing.T, w world) {
	ctx := t.Context()
	ana, beka := w.signUp(t, "ana"), w.signUp(t, "beka")
	must(t, ana.teams.Create(ctx, "Ops", "Servers", ""))
	ana.sync(t)
	team := ana.only(t)
	if team.Name != "Ops" || team.Role != "owner" || len(team.Vaults) != 1 || team.Vaults[0].Name != "Servers" {
		t.Fatalf("new team %+v", team)
	}
	servers := team.Vaults[0].ID
	must(t, ana.teams.CreateVault(ctx, team.ID, "Secret"))
	ana.sync(t)
	secret := ana.only(t).Vaults[0]
	if secret.Name != "Secret" {
		t.Fatalf("vaults %+v", ana.only(t).Vaults)
	}
	web := ana.save(t, servers, 0, "web", "10.0.0.1")
	ana.save(t, secret.ID, 0, "vault", "10.0.0.5")
	ana.sync(t)

	// Beka reads one vault, and can't change it.
	ana.admit(t, beka, "member", map[string]int{servers: 1})
	if v := beka.only(t); len(v.Vaults) != 1 || v.Vaults[0].ID != servers || v.Vaults[0].Access != 1 || v.Role != "member" {
		t.Fatalf("beka's team %+v", v)
	}
	if got := beka.hosts(t, ""); got != "web=10.0.0.1" {
		t.Fatalf("beka has %q", got)
	}
	if inv, err := beka.teams.Invites(ctx, team.ID); err != nil || len(inv) != 0 {
		t.Fatalf("a member sees invites: %+v %v", inv, err)
	}
	beka.save(t, servers, 0, "extra", "6.6.6.6")
	beka.sync(t)
	ana.sync(t)
	if got := ana.hosts(t, servers); got != "web=10.0.0.1" {
		t.Fatalf("a reader wrote: %q", got)
	}

	// With write access changes go both ways, and each side sees whose they are.
	must(t, ana.teams.SetAccess(ctx, team.ID, beka.member(t, beka.email).Account, map[string]int{servers: 2}))
	beka.sync(t)
	list, _ := beka.store.List(servers)
	for _, h := range list {
		if h.Name == "web" {
			beka.save(t, servers, h.ID, "web", "10.0.0.2")
		}
	}
	beka.sync(t)
	ana.sync(t)
	h, err := ana.store.Get(web)
	must(t, err)
	if h.Hostname != "10.0.0.2" || h.ChangedBy != ana.member(t, beka.email).Account {
		t.Fatalf("ana has %+v", h)
	}

	// Another computer of Beka's knows the team through the personal vault.
	laptop := w.second(t, beka)
	if got := laptop.hosts(t, ""); got != beka.hosts(t, "") {
		t.Fatalf("laptop has %q, beka %q", got, beka.hosts(t, ""))
	}

	// An admin sees every vault. Back to reading one: the other goes away, unsent changes too.
	must(t, ana.teams.SetRole(ctx, team.ID, beka.member(t, beka.email).Account, "admin", nil))
	beka.sync(t)
	if got := beka.hosts(t, secret.ID); got != "vault=10.0.0.5" {
		t.Fatalf("admin has %q", got)
	}
	must(t, beka.teams.RenameVault(ctx, team.ID, secret.ID, "Private"))
	must(t, ana.teams.SetRole(ctx, team.ID, ana.member(t, beka.email).Account, "member", map[string]int{servers: 1}))
	ana.sync(t)
	if v := ana.only(t).Vaults; v[0].Name != "Private" || v[0].NeedsNewKey || ana.gen(secret.ID) != 2 {
		t.Fatalf("vaults %+v", v)
	}
	beka.save(t, servers, 0, "unsent", "10.0.0.8")
	beka.sync(t)
	if a, b := beka.hosts(t, ""), ana.hosts(t, servers); strings.Contains(a, "unsent") || strings.Contains(a, "vault=") {
		t.Fatalf("beka has %q, ana %q", a, b)
	}
	if v := beka.only(t).Vaults; len(v) != 1 {
		t.Fatalf("beka's vaults %+v", v)
	}
	if err := beka.teams.Rename(ctx, team.ID, "Mine"); err == nil {
		t.Fatal("a member renamed the team")
	}

	// Signing out takes the team off this computer; signing in brings it back.
	must(t, laptop.svc.SignOut(ctx))
	if got := laptop.hosts(t, ""); got != "" {
		t.Fatalf("after signing out: %q", got)
	}
	must(t, ana.teams.DeleteVault(ctx, team.ID, secret.ID))
	ana.sync(t)
	if v := ana.only(t).Vaults; len(v) != 1 || ana.hosts(t, secret.ID) != "" {
		t.Fatalf("vaults %+v", v)
	}
}

// remove signs a removal and gives it to the fake server, without the sync before and the new key after it.
func (w world) remove(t *testing.T, owner *person, account string) {
	t.Helper()
	sess := owner.svc.session
	w.fake.mu.Lock()
	defer w.fake.mu.Unlock()
	for _, ft := range w.fake.teams {
		rec, next, err := ft.team.Sign(sess.Identity, sess.AccountID, 1, e2e.TeamRecord{Type: e2e.TeamRemove, Account: account})
		must(t, err)
		ft.team, ft.log = next, append(ft.log, rec)
		ft.left[account] = next.Seq()
		for _, k := range ft.keys {
			delete(k, account)
		}
	}
}

// twoInTeam is Ana's team with Beka, who may write to its one vault.
func twoInTeam(t *testing.T) (w world, ana, beka *person, vault string) {
	w = fakeWorld(t)
	ana, beka = w.signUp(t, "ana"), w.signUp(t, "beka")
	must(t, ana.teams.Create(t.Context(), "Ops", "Servers", ""))
	ana.sync(t)
	vault = ana.only(t).Vaults[0].ID
	ana.save(t, vault, 0, "web", "10.0.0.1")
	ana.sync(t)
	ana.admit(t, beka, "member", map[string]int{vault: 2})
	return w, ana, beka, vault
}

func TestRemovedMember(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	beka.save(t, vault, 0, "db", "10.0.0.3")
	beka.sync(t)
	w.remove(t, ana, beka.member(t, beka.email).Account)
	beka.sync(t)
	if got := beka.hosts(t, ""); got != "" || len(beka.teams.List().Teams) != 0 {
		t.Fatalf("after the removal: %q, %+v", got, beka.teams.List())
	}
	if j, _ := beka.store.Joins(); len(j) != 0 {
		t.Fatalf("joins %+v", j)
	}
	// Ana hadn't seen Beka's host: it's held back, because it could be a forgery now. The rest still syncs.
	ana.save(t, vault, 0, "new", "10.0.0.4")
	ana.sync(t)
	if got := ana.hosts(t, vault); got != "new=10.0.0.4 web=10.0.0.1" {
		t.Fatalf("ana has %q", got)
	}
}

// Without a signed record the service can't take a team away, show an older log, or add one of its own.
func TestServerCantChangeTeams(t *testing.T) {
	broken := func(p *person, want error) {
		t.Helper()
		_ = p.svc.SyncNow(context.Background())
		p.svc.mu.Lock()
		defer p.svc.mu.Unlock()
		for _, in := range p.svc.now.byID {
			if !errors.Is(in.err, want) {
				t.Fatalf("got %v, want %v", in.err, want)
			}
		}
		if len(p.svc.now.byID) != 1 {
			t.Fatalf("%d teams", len(p.svc.now.byID))
		}
	}
	w, ana, beka, _ := twoInTeam(t)
	me := beka.member(t, beka.email).Account

	w.fake.hideTeams = true
	broken(beka, ErrTeamMissing)
	w.fake.teams[ana.only(t).ID].left[me] = 2 // "you left", with an older record
	broken(beka, ErrRollback)
	w.fake.teams[ana.only(t).ID].left[me] = uint64(len(w.fake.teams[ana.only(t).ID].log))
	broken(beka, ErrTeamMissing)
	delete(w.fake.teams[ana.only(t).ID].left, me)
	w.fake.hideTeams = false

	w.fake.oldLog = 1
	broken(beka, ErrRollback)
	w.fake.oldLog = 0
	beka.sync(t)
	if got := beka.hosts(t, ""); got != "web=10.0.0.1" {
		t.Fatalf("beka has %q", got)
	}

	// Somebody makes a team and signs Beka in without being asked: possible with the public keys alone.
	mallory := w.signUp(t, "mallory")
	must(t, mallory.teams.Create(t.Context(), "Ops", "Servers", ""))
	mallory.sync(t)
	ft := w.fake.teams[mallory.only(t).ID]
	tag := sha256.Sum256([]byte("made up"))
	bm := w.fake.teams[ana.only(t).ID].team.Members[me]
	rec, next, err := ft.team.Sign(mallory.svc.session.Identity, mallory.svc.session.AccountID, 1, e2e.TeamRecord{Type: e2e.TeamAddMember, Account: me,
		EmailTag: bm.EmailTag, EncKey: bm.EncKey, SigKey: bm.SigKey, Invite: tag[:], Role: e2e.RoleAdmin})
	must(t, err)
	ft.team, ft.log = next, append(ft.log, rec)
	beka.sync(t)
	if v := beka.teams.List(); len(v.Teams) != 1 || len(v.Unconfirmed) != 1 {
		t.Fatalf("teams %+v", v)
	}
	if v, _ := beka.store.Vaults(); len(v) != 1 {
		t.Fatalf("vaults %+v", v)
	}
}

// A key the log doesn't name isn't used, and nothing is sent with it.
func TestServerCantSwapTeamKey(t *testing.T) {
	w, ana, beka, vault := twoInTeam(t)
	me := beka.svc.session
	key, _ := e2e.NewVaultKey()
	bad, err := e2e.WrapVaultKey(me.Identity.EncryptionPublicKey(), vault, 1, key)
	must(t, err)
	w.fake.teams[ana.only(t).ID].keys[vault][me.AccountID] = b64.EncodeToString(bad)
	before := w.fake.vaults[vault].seq
	beka.save(t, vault, 0, "secret", "10.0.0.7")
	must(t, beka.svc.SyncNow(t.Context()))
	if v := beka.only(t).Vaults; len(v) != 1 || v[0].LastError == "" {
		t.Fatalf("vaults %+v", v)
	}
	if w.fake.vaults[vault].seq != before {
		t.Fatal("something was sent")
	}
	if got := beka.hosts(t, vault); got != "secret=10.0.0.7 web=10.0.0.1" {
		t.Fatalf("beka has %q", got)
	}
}

// Two admins at once: the second change is signed again on top of the first.
func TestTeamChangesRace(t *testing.T) {
	_, ana, beka, _ := twoInTeam(t)
	team := ana.only(t).ID
	must(t, ana.teams.SetRole(t.Context(), team, ana.member(t, beka.email).Account, "admin", nil))
	beka.sync(t)
	ana.svc.bg.Wait()
	must(t, beka.teams.CreateVault(t.Context(), team, "Two"))
	beka.svc.bg.Wait()
	must(t, ana.teams.Rename(t.Context(), team, "Ops 2"))
	ana.sync(t)
	beka.sync(t)
	if a, b := ana.only(t), beka.only(t); a.Name != "Ops 2" || b.Name != "Ops 2" || len(a.Vaults) != 2 || len(b.Vaults) != 2 {
		t.Fatalf("ana %+v beka %+v", a, b)
	}
}

// Nothing readable reaches the service but the team's name and the emails.
func TestTeamServerSeesNoSecrets(t *testing.T) {
	w, ana, _, vault := twoInTeam(t)
	code, err := ana.teams.Invite(t.Context(), ana.only(t).ID, "x@example.com", "member", nil)
	must(t, err)
	all := strings.Join(w.fake.blobs, "\n")
	for _, r := range w.fake.teams[ana.only(t).ID].log {
		all += string(r.Body)
	}
	for _, s := range []string{"10.0.0.1", "Servers", "example.com", code} {
		if strings.Contains(all, s) {
			t.Fatalf("the service got %q", s)
		}
	}
	_ = vault
}
