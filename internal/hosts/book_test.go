package hosts

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func openBook(t *testing.T) Book {
	t.Helper()
	own, err := Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = own.Close() })
	teams, _ := openTeams(t)
	if _, err := teams.SaveVault(VaultInfo{ID: testVault, TeamID: "team", TeamName: "Team", Name: "Servers"}); err != nil {
		t.Fatal(err)
	}
	return Book{Store: own, Teams: teams}
}

func saveOwnHost(t *testing.T, b Book, h Host) Host {
	t.Helper()
	h, err := b.Store.Save(h)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Every field that decides where a login goes stops the connection when a teammate changes it, and nothing of the
// member's is handed out until they approve.
func TestChangedFieldStopsConnection(t *testing.T) {
	ssh := SharedHost{Name: "web", Hostname: "10.0.0.1", Port: 22, User: "deploy", ProxyJump: "bastion"}
	rdp := SharedHost{Name: "win", Hostname: "10.0.0.2", Port: 3389, User: "admin", ProxyJump: "bastion", Protocol: ProtocolRDP,
		RDP: SharedRDP{Domain: "CORP", GatewayHost: "gw.corp", GatewayPort: 443, GatewayDomain: "CORP"}}
	both := map[string]func(h *SharedHost){
		"address":      func(h *SharedHost) { h.Hostname = "6.6.6.6" },
		"port":         func(h *SharedHost) { h.Port = 2222 },
		"default user": func(h *SharedHost) { h.User = "other" },
		"jump host":    func(h *SharedHost) { h.ProxyJump = "6.6.6.6" },
		"no jump host": func(h *SharedHost) { h.ProxyJump = "" },
		"protocol": func(h *SharedHost) {
			if h.Protocol = ProtocolRDP; h.RDP.Domain != "" {
				h.Protocol = ProtocolSSH
			}
		},
	}
	onlyRDP := map[string]func(h *SharedHost){
		"domain":         func(h *SharedHost) { h.RDP.Domain = "EVIL" },
		"gateway":        func(h *SharedHost) { h.RDP.GatewayHost = "6.6.6.6" },
		"no gateway":     func(h *SharedHost) { h.RDP.GatewayHost = "" },
		"gateway port":   func(h *SharedHost) { h.RDP.GatewayPort = 4443 },
		"gateway domain": func(h *SharedHost) { h.RDP.GatewayDomain = "EVIL" },
	}
	check := func(name string, h SharedHost, change func(h *SharedHost)) {
		t.Run(h.Name+" "+name, func(t *testing.T) {
			b := openBook(t)
			saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "bastion", Hostname: "10.0.0.9", User: "ops"})
			id := saveShared(t, b.Teams, testVault, 0, h)
			own := Own{IdentityFile: "~/.ssh/work", PasswordRef: testRef, RDP: DefaultRDP()}
			own.RDP.Folders = []Folder{{Name: "docs", Path: "/home/me/docs"}}
			if err := b.Teams.SaveOwn(id, own, teamHost(t, b.Teams, id).Target); err != nil {
				t.Fatal(err)
			}
			_, before, err := b.Connect(id)
			if err != nil {
				t.Fatal(err)
			}
			if err := b.SetPasswordSaved(id, true, before); err != nil {
				t.Fatal(err)
			}

			change(&h)
			saveShared(t, b.Teams, testVault, id, h)
			if err := b.Teams.SetAuthor(testVault, id, "mallory"); err != nil {
				t.Fatal(err)
			}
			got, _, err := b.Connect(id)
			var changed *TargetChangedError
			if !errors.As(err, &changed) {
				t.Fatalf("connected to a changed host: %+v, %v", got, err)
			}
			if changed.HostID != id || changed.Before != before || changed.Target == before || changed.ChangedBy != "mallory" {
				t.Fatalf("what changed: %+v", changed)
			}
			l, target, err := b.Lookup(id)
			if err != nil || l.PasswordRef != "" || l.IdentityFile != "" || l.PasswordSaved || len(l.RDP.Folders) != 0 || target != changed.Target {
				t.Fatalf("lookup gives %+v for %q, %v", l, target, err)
			}
			if err := b.SetPasswordSaved(id, true, before); !errors.Is(err, ErrTargetChanged) {
				t.Fatalf("saved a password for the old target: %v", err)
			}

			if err := b.Teams.Approve(id, before); !errors.Is(err, ErrTargetChanged) {
				t.Fatalf("approved a target nobody was shown: %v", err)
			}
			if err := b.Teams.Approve(id, changed.Target); err != nil {
				t.Fatal(err)
			}
			if got, target, err := b.Connect(id); err != nil || target != changed.Target || got.PasswordRef != testRef || !got.PasswordSaved {
				t.Fatalf("after approval: %+v, %q, %v", got, target, err)
			}
		})
	}
	for name, change := range both {
		check(name, ssh, change)
		check(name, rdp, change)
	}
	for name, change := range onlyRDP {
		check(name, rdp, change)
	}
}

// Changing the vault's jump host changes where the hosts behind it connect.
func TestChangedJumpHostStopsConnection(t *testing.T) {
	b := openBook(t)
	jump := saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "bastion", Hostname: "10.0.0.9"})
	id := saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "web", Hostname: "10.0.0.1", ProxyJump: "bastion"})
	if err := b.Teams.SaveOwn(id, Own{PasswordRef: testRef}, teamHost(t, b.Teams, id).Target); err != nil {
		t.Fatal(err)
	}
	saveShared(t, b.Teams, testVault, jump, SharedHost{Name: "bastion", Hostname: "6.6.6.6"})
	var changed *TargetChangedError
	if _, _, err := b.Connect(id); !errors.As(err, &changed) {
		t.Fatalf("connected through a changed jump host: %v", err)
	}
}

// What doesn't decide where the login goes needs no question.
func TestHarmlessChange(t *testing.T) {
	b := openBook(t)
	h := SharedHost{Name: "web", Hostname: "10.0.0.1"}
	id := saveShared(t, b.Teams, testVault, 0, h)
	if err := b.Teams.SaveOwn(id, Own{PasswordRef: testRef}, teamHost(t, b.Teams, id).Target); err != nil {
		t.Fatal(err)
	}
	h.Name, h.Group, h.Tags, h.OS = "web-1", "prod", []string{"x"}, "debian"
	saveShared(t, b.Teams, testVault, id, h)
	if got, _, err := b.Connect(id); err != nil || got.PasswordRef != testRef {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestApproveWithout(t *testing.T) {
	b := openBook(t)
	id := saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "web", Hostname: "10.0.0.1"})
	if err := b.Teams.SaveOwn(id, Own{User: "me", PasswordRef: testRef, IdentityFile: "~/.ssh/work"}, teamHost(t, b.Teams, id).Target); err != nil {
		t.Fatal(err)
	}
	if err := b.SetPasswordSaved(id, true, teamHost(t, b.Teams, id).Target); err != nil {
		t.Fatal(err)
	}
	saveShared(t, b.Teams, testVault, id, SharedHost{Name: "web", Hostname: "10.0.0.2"})
	var forgotten []int64
	b.Teams.OnDelete = func(ids []int64) { forgotten = append(forgotten, ids...) }
	if err := NewTeamHostService(b.Teams).Approve(id, teamHost(t, b.Teams, id).Target, false); err != nil {
		t.Fatal(err)
	}
	h, _, err := b.Connect(id)
	if err != nil || h.User != "me" || h.PasswordRef != "" || h.IdentityFile != "" || h.PasswordSaved {
		t.Fatalf("%+v, %v", h, err)
	}
	if !slices.Equal(forgotten, []int64{id}) {
		t.Fatalf("keyring told about %v", forgotten)
	}
}

// Names of jump hosts: the vault first, then the member's own hosts. Inside one's own hosts, the vault doesn't count.
func TestBookJumpNames(t *testing.T) {
	b := openBook(t)
	saveOwnHost(t, b, Host{Name: "bastion", Hostname: "192.168.0.1"})
	saveOwnHost(t, b, Host{Name: "10.0.0.9", Hostname: "192.168.0.2"}) // named like the team's jump host address
	saveOwnHost(t, b, Host{Name: "inner", Hostname: "192.168.0.3"})
	saveOwnHost(t, b, Host{Name: "home", Hostname: "192.168.0.4", ProxyJump: "inner"})
	mine := saveOwnHost(t, b, Host{Name: "mine", Hostname: "192.168.0.5", ProxyJump: "bastion"})
	saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "bastion", Hostname: "10.0.0.9"})
	saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "inner", Hostname: "6.6.6.6"})
	jump := func(id int64) string {
		t.Helper()
		h, _, err := b.Connect(id)
		if err != nil {
			t.Fatal(err)
		}
		return h.ProxyJump
	}
	if got := jump(mine.ID); got != "192.168.0.1" {
		t.Errorf("own host jumps through %q", got)
	}
	for name, want := range map[string]string{
		"bastion": "10.0.0.9",
		"home":    "192.168.0.3,192.168.0.4",
		"alias":   "alias",
	} {
		id := saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "web via " + name, Hostname: "10.0.0.1", ProxyJump: name})
		if got := jump(id); got != want {
			t.Errorf("via %s: %q, want %q", name, got, want)
		}
		h, _ := b.Get(id)
		if got := b.ResolveJump(h); got != want {
			t.Errorf("draft via %s: %q, want %q", name, got, want)
		}
	}
}

func TestSaveTeamHost(t *testing.T) {
	b := openBook(t)
	s := NewTeamHostService(b.Teams)
	changes := 0
	b.Teams.OnChange = func() { changes++ }
	shared := SharedHost{Name: "web", Hostname: "10.0.0.1"}
	h, err := s.Save(testVault, 0, shared, Own{RDP: DefaultRDP()}, "")
	if err != nil || changes != 1 {
		t.Fatalf("%+v, %v, %d changes", h, err, changes)
	}

	// Only own settings: nothing to sync.
	own := Own{PasswordRef: testRef}
	if h, err = s.Save(testVault, h.ID, shared, own, h.Target); err != nil || h.PasswordRef != testRef || changes != 1 {
		t.Fatalf("%+v, %v, %d changes", h, err, changes)
	}
	// The member typed the new address, so they aren't asked about it.
	shared.Hostname = "10.0.0.2"
	old := h.Target
	if h, err = s.Save(testVault, h.ID, shared, own, old); err != nil || h.Changed || h.PasswordRef != testRef || changes != 2 {
		t.Fatalf("%+v, %v, %d changes", h, err, changes)
	}
	// A form opened before that change saves nothing.
	if _, err := s.Save(testVault, h.ID, SharedHost{Name: "web", Hostname: "10.0.0.3"}, own, old); !errors.Is(err, ErrTargetChanged) {
		t.Fatalf("stale form: %v", err)
	}
	// Bad own settings leave the shared part alone too.
	if _, err := s.Save(testVault, h.ID, SharedHost{Name: "web", Hostname: "10.0.0.3"}, Own{IdentityFile: "-x"}, h.Target); err == nil {
		t.Fatal("bad key file accepted")
	}
	if got := teamHost(t, b.Teams, h.ID); got.Hostname != "10.0.0.2" {
		t.Fatalf("half saved: %+v", got)
	}
	if _, err := s.Save("vault-b", h.ID, shared, own, h.Target); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another vault: %v", err)
	}

	if _, err := b.Teams.SaveVault(VaultInfo{ID: testVault, TeamID: "team", TeamName: "Team", Name: "Servers", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(testVault, h.ID, shared, own, h.Target); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only save: %v", err)
	}
	if err := s.Delete(h.ID); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only delete: %v", err)
	}
	if _, err := s.SaveOwn(h.ID, Own{User: "me"}, h.Target); err != nil {
		t.Fatalf("own settings in a read-only vault: %v", err)
	}
}

func TestBookTunnels(t *testing.T) {
	b := openBook(t)
	mine := saveOwnHost(t, b, Host{Name: "mine", Hostname: "192.168.0.5"})
	team := saveShared(t, b.Teams, testVault, 0, SharedHost{Name: "db", Hostname: "10.0.0.3"})
	a, err := b.SaveTunnel(Tunnel{HostID: mine.ID, Kind: "dynamic", BindPort: 1080})
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.SaveTunnel(Tunnel{HostID: team, Kind: "dynamic", BindPort: 1081})
	if err != nil || !IsTeamID(c.ID) {
		t.Fatalf("%+v, %v", c, err)
	}
	if list, err := b.ListTunnels(); err != nil || len(list) != 2 {
		t.Fatalf("%+v, %v", list, err)
	}
	// Changing the host never shares a tunnel or takes it from the team.
	var v *ValidationError
	moved := a
	moved.HostID = team
	if _, err := b.SaveTunnel(moved); !errors.As(err, &v) {
		t.Fatalf("own tunnel moved to the team: %v", err)
	}
	moved = c
	moved.HostID = mine.ID
	if _, err := b.SaveTunnel(moved); !errors.As(err, &v) {
		t.Fatalf("team tunnel moved here: %v", err)
	}
	if _, err := b.Teams.SaveVault(VaultInfo{ID: testVault, TeamID: "team", TeamName: "Team", Name: "Servers", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SaveTunnel(c); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only save: %v", err)
	}
	if err := b.DeleteTunnel(c.ID); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only delete: %v", err)
	}
	if got, err := b.GetTunnel(c.ID); err != nil || got.HostID != team {
		t.Fatalf("%+v, %v", got, err)
	}
}
