package hosts

import (
	"errors"
	"slices"
	"testing"
)

// shareSetup has web behind bastion behind edge, a tunnel through web, and passwords like the keyring would.
func shareSetup(t *testing.T) (Book, *TeamHostService, map[int64]string, Host, Host) {
	t.Helper()
	b := openBook(t)
	keys := map[int64]string{}
	drop := func(ids []int64) {
		for _, id := range ids {
			delete(keys, id)
		}
	}
	b.Store.OnDelete, b.Teams.OnDelete = drop, drop
	s := NewTeamHostService(b, func(from, to int64, target string) error {
		keys[to] = keys[from]
		return b.SetPasswordSaved(to, true, target)
	})
	saveOwnHost(t, b, Host{Name: "edge", Hostname: "10.0.0.1"})
	bastion := saveOwnHost(t, b, Host{Name: "bastion", Hostname: "10.0.0.2", User: "ops", ProxyJump: "edge", IdentityFile: "~/.ssh/jump"})
	web := saveOwnHost(t, b, Host{Name: "web", Hostname: "10.0.0.3", User: "me", ProxyJump: "Bastion", IdentityFile: "~/.ssh/work", PasswordRef: testRef, Group: "Prod"})
	keys[web.ID] = "secret"
	if err := b.Store.SetPasswordSaved(web.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Store.SaveTunnel(Tunnel{Name: "db", HostID: web.ID, Kind: "local", BindPort: 5432, TargetHost: "localhost", TargetPort: 5432}); err != nil {
		t.Fatal(err)
	}
	return b, s, keys, web, bastion
}

func TestSharePlan(t *testing.T) {
	b, s, _, web, bastion := shareSetup(t)
	p, err := s.SharePlan(testVault, []int64{web.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Hosts) != 1 || p.Hosts[0].Problem != "" || p.Hosts[0].Target != "10.0.0.3" ||
		!slices.Equal(p.Hosts[0].Keeps, []string{"saved password", "password manager reference", "key file"}) {
		t.Fatalf("hosts: %+v", p.Hosts)
	}
	if len(p.Jumps) != 2 || p.Jumps[0].Name != "edge" || p.Jumps[1].Name != "bastion" {
		t.Fatalf("jumps: %+v", p.Jumps)
	}
	if !slices.Equal(p.Tunnels, []string{"db"}) || len(p.NeededBy) != 0 {
		t.Fatalf("tunnels %v, needed by %v", p.Tunnels, p.NeededBy)
	}
	if p, err = s.SharePlan(testVault, []int64{bastion.ID}); err != nil || !slices.Equal(p.NeededBy, []string{"web"}) {
		t.Fatalf("needed by %v, %v", p.NeededBy, err)
	}
	// The vault's bastion is another computer: said, because the shared host will go through that one.
	saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "bastion", Hostname: "10.9.9.9"})
	saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "WEB", Hostname: "10.9.9.8"})
	if p, err = s.SharePlan(testVault, []int64{web.ID}); err != nil || p.Hosts[0].OtherJump != "bastion" || p.Hosts[0].Problem == "" || len(p.Jumps) != 0 {
		t.Fatalf("plan: %+v, %v", p, err)
	}
	alias := saveOwnHost(t, b, Host{Name: "alias", Alias: "work"})
	if p, err = s.SharePlan(testVault, []int64{alias.ID}); err != nil || p.Hosts[0].Problem == "" {
		t.Fatalf("a host without an address: %+v, %v", p, err)
	}
}

func TestShareCopy(t *testing.T) {
	b, s, keys, web, _ := shareSetup(t)
	out, err := s.Share(testVault, []int64{web.ID}, ShareOptions{Jumps: true, Users: false})
	if err != nil {
		t.Fatal(err)
	}
	h, target, err := b.Connect(out[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if h.User != "me" || h.IdentityFile != "~/.ssh/work" || h.PasswordRef != testRef || !h.PasswordSaved || keys[h.ID] != "secret" {
		t.Fatalf("own settings: %+v", h)
	}
	// Login names weren't shared, so the jump hosts have none.
	if h.ProxyJump != "10.0.0.1,10.0.0.2" || target == "" {
		t.Fatalf("jump %q, target %q", h.ProxyJump, target)
	}
	shared, err := b.Teams.Shared(testVault)
	if err != nil || len(shared) != 3 {
		t.Fatalf("shared: %v, %v", shared, err)
	}
	for _, x := range shared {
		if x.User != "" {
			t.Fatalf("%s shares the login name %q", x.Name, x.User)
		}
	}
	if _, err := b.Store.Get(web.ID); err != nil || keys[web.ID] != "secret" {
		t.Fatalf("the own host is gone after a copy: %v", err)
	}
	if list, _ := b.Teams.Tunnels(""); len(list) != 0 {
		t.Fatalf("a copy shared tunnels: %+v", list)
	}
}

func TestShareMove(t *testing.T) {
	b, s, keys, web, bastion := shareSetup(t)
	if _, err := s.Share(testVault, []int64{bastion.ID}, ShareOptions{Move: true}); err == nil {
		t.Fatal("moved the jump host of another own host")
	}
	out, err := s.Share(testVault, []int64{web.ID, bastion.ID}, ShareOptions{Move: true, Users: true})
	if err != nil {
		t.Fatal(err)
	}
	if out[0].From != web.ID || out[1].From != bastion.ID {
		t.Fatalf("out: %+v", out)
	}
	list, err := b.Store.List()
	if err != nil || len(list) != 1 || list[0].Name != "edge" {
		t.Fatalf("own hosts left: %+v, %v", list, err)
	}
	h, _, err := b.Connect(out[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	// edge wasn't shared: this member still gets it from their own hosts.
	if h.User != "me" || h.ProxyJump != "10.0.0.1,ops@10.0.0.2" || keys[h.ID] != "secret" || len(keys) != 1 {
		t.Fatalf("moved: %+v, keys for %d", h, len(keys))
	}
	tunnels, err := b.ListTunnels()
	if err != nil || len(tunnels) != 1 || tunnels[0].HostID != h.ID || !IsTeamID(tunnels[0].ID) {
		t.Fatalf("tunnels: %+v, %v", tunnels, err)
	}
}

// A failure in the middle leaves both sides as they were.
func TestShareAllOrNothing(t *testing.T) {
	b, s, keys, web, _ := shareSetup(t)
	s.copyPassword = func(int64, int64, string) error { return errors.New("keyring locked") }
	if _, err := s.Share(testVault, []int64{web.ID}, ShareOptions{Move: true, Jumps: true}); err == nil {
		t.Fatal("no error")
	}
	if list, _ := b.Teams.List(""); len(list) != 0 {
		t.Fatalf("left in the vault: %+v", list)
	}
	if _, err := b.Store.Get(web.ID); err != nil || keys[web.ID] != "secret" {
		t.Fatalf("the own host: %v", err)
	}
	if list, _ := b.Store.ListTunnels(); len(list) != 1 {
		t.Fatalf("own tunnels: %+v", list)
	}
}

func TestShareReadOnly(t *testing.T) {
	b, s, _, web, _ := shareSetup(t)
	if _, err := b.Teams.SaveVault(VaultInfo{ID: testVault, TeamID: "team", TeamName: "Team", Name: "Servers", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SharePlan(testVault, []int64{web.ID}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("plan: %v", err)
	}
	if _, err := s.Share(testVault, []int64{web.ID}, ShareOptions{}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("share: %v", err)
	}
	if _, err := s.SaveSnippet(testVault, Snippet{Name: "x", Command: "ls"}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("snippet: %v", err)
	}
	if err := s.DeleteSnippet(testVault, 1); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("delete snippet: %v", err)
	}
}

func TestSetTeamUser(t *testing.T) {
	b, s, _, _, _ := shareSetup(t)
	id := saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "db", Hostname: "10.0.0.8", User: "postgres"})
	h, err := s.SetUser(id, "me")
	if err != nil || h.User != "me" || h.OwnUser != "me" || h.SharedUser != "postgres" || h.Changed {
		t.Fatalf("%+v, %v", h, err)
	}
	if h, err = s.SetUser(id, "postgres"); err != nil || h.User != "postgres" || h.OwnUser != "" {
		t.Fatalf("%+v, %v", h, err)
	}
	saveShared(t, b.Teams, testVault, id, SharedHost{Name: "db", Hostname: "6.6.6.6", User: "postgres"})
	if _, err := s.SetUser(id, "me"); !errors.Is(err, ErrTargetChanged) {
		t.Fatalf("a changed host was approved by saving a login name: %v", err)
	}
}

// The Test button resolves the jump host of a new team host in its vault first.
func TestResolveJumpInVault(t *testing.T) {
	b, _, _, _, _ := shareSetup(t)
	saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "bastion", Hostname: "10.9.9.9", User: "team"})
	for vault, want := range map[string]string{"": "10.0.0.1,ops@10.0.0.2", testVault: "team@10.9.9.9"} {
		if got, err := b.ResolveJumpIn(vault, Host{Name: "new", ProxyJump: "bastion"}); err != nil || got != want {
			t.Errorf("vault %q: %q, %v; want %q", vault, got, err, want)
		}
	}
}
