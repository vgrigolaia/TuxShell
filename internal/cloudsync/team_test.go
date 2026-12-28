package cloudsync

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

const teamVault = "team-vault-0000001"

// member is one computer in a team vault.
type member struct {
	store  *hosts.TeamStore
	engine *Engine
}

func joinTeam(t *testing.T, f *fakeServer, c *computer, key e2e.VaultKey) *member {
	t.Helper()
	store, err := hosts.OpenTeams(filepath.Join(t.TempDir(), "teams.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	m := &member{store: store, engine: secondVault(t, f, c, teamVault, key).engine}
	m.engine.Local = TeamLocal{Store: store, VaultID: teamVault}
	return m
}

func (m *member) sync(t *testing.T) {
	t.Helper()
	if err := m.engine.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (m *member) save(t *testing.T, id int64, h hosts.SharedHost) int64 {
	t.Helper()
	id, _, err := m.store.SaveShared(teamVault, id, h)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (m *member) byName(t *testing.T, name string) hosts.TeamHost {
	t.Helper()
	list, err := m.store.List(teamVault)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range list {
		if h.Name == name {
			return h
		}
	}
	t.Fatalf("no %q in %+v", name, list)
	return hosts.TeamHost{}
}

func team(t *testing.T) (one, two *member, personal *computer) {
	t.Helper()
	f, a, b := setup(t)
	key, err := e2e.NewVaultKey()
	if err != nil {
		t.Fatal(err)
	}
	return joinTeam(t, f, a, key), joinTeam(t, f, b, key), a
}

func TestTeamVaultSyncs(t *testing.T) {
	one, two, personal := team(t)
	web := one.save(t, 0, hosts.SharedHost{Name: "web", Hostname: "10.0.0.1", Tags: []string{"prod"}})
	if _, err := one.store.SaveSnippet(teamVault, hosts.Snippet{Name: "logs", Command: "journalctl -f"}); err != nil {
		t.Fatal(err)
	}
	if _, err := one.store.SaveTunnel(teamVault, hosts.Tunnel{HostID: web, Kind: "local", BindPort: 5432, TargetHost: "localhost", TargetPort: 5432}); err != nil {
		t.Fatal(err)
	}
	one.sync(t)
	two.sync(t)
	got := two.byName(t, "web")
	if got.Hostname != "10.0.0.1" || !hosts.IsTeamID(got.ID) {
		t.Fatalf("got %+v", got)
	}
	if list, _ := two.store.Snippets(teamVault); len(list) != 1 || list[0].Command != "journalctl -f" {
		t.Fatalf("snippets %+v", list)
	}
	if list, _ := two.store.Tunnels(teamVault); len(list) != 1 || list[0].HostID != got.ID {
		t.Fatalf("tunnels %+v", list)
	}
	// Nothing of it reaches the personal hosts, so it can't get into the personal vault.
	personal.sync(t)
	equal(t, personal.names(t), nil)

	if err := two.store.Delete(teamVault, got.ID); err != nil {
		t.Fatal(err)
	}
	two.sync(t)
	one.sync(t)
	if list, _ := one.store.List(teamVault); len(list) != 0 {
		t.Fatalf("still there: %+v", list)
	}
}

// A member's own settings never leave the computer, survive edits by others, and wait when the address changes.
func TestOwnSettingsStayHere(t *testing.T) {
	one, two, _ := team(t)
	shared := hosts.SharedHost{Name: "web", Hostname: "10.0.0.1"}
	id := one.save(t, 0, shared)
	one.sync(t)
	two.sync(t)

	h := two.byName(t, "web")
	own := hosts.Own{User: "secret-user", IdentityFile: "~/.ssh/secret-key", PasswordRef: "op://Private/secret-item/password", RDP: hosts.DefaultRDP()}
	if err := two.store.SaveOwn(h.ID, own, h.Target); err != nil {
		t.Fatal(err)
	}
	h = two.byName(t, "web")
	if err := two.store.SetPasswordSaved(h.ID, true, h.Target); err != nil {
		t.Fatal(err)
	}
	recs, err := two.engine.Local.Records(KindHost, two.engine.refs())
	if err != nil || len(recs) != 1 {
		t.Fatalf("%v, %v", recs, err)
	}
	if bytes.Contains(recs[0].Data, []byte("secret")) || bytes.Contains(recs[0].Data, []byte("assword")) {
		t.Fatalf("own settings would be sent: %s", recs[0].Data)
	}

	shared.Group = "Production"
	one.save(t, id, shared)
	one.sync(t)
	two.sync(t)
	if h = two.byName(t, "web"); h.Group != "Production" || h.Changed || h.PasswordRef != own.PasswordRef || !h.PasswordSaved {
		t.Fatalf("after a harmless edit: %+v", h)
	}

	shared.Hostname = "6.6.6.6"
	one.save(t, id, shared)
	one.sync(t)
	two.sync(t)
	if h = two.byName(t, "web"); !h.Changed || h.PasswordRef != "" || h.PasswordSaved || h.IdentityFile != "" {
		t.Fatalf("the login would go to the new address: %+v", h)
	}
}

// Own settings put into a shared record by another client are ignored.
func TestSharedRecordCantSetOwn(t *testing.T) {
	one, _, _ := team(t)
	data, err := json.Marshal(hosts.Host{Name: "web", Hostname: "10.0.0.1", IdentityFile: "~/.ssh/id_ed25519", PasswordRef: "op://a/b/c",
		PasswordSaved: true, RDPCert: "aa", Protocol: hosts.ProtocolRDP, RDP: hosts.RDP{HomeFolder: true, Clipboard: true, USB: []hosts.USBDevice{{ID: "046d:c52b"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := one.engine.Local.Put(KindHost, 0, data, one.engine.refs()); err != nil {
		t.Fatal(err)
	}
	h := one.byName(t, "web")
	if h.IdentityFile != "" || h.PasswordRef != "" || h.PasswordSaved || h.RDPCert != "" || h.RDP.HomeFolder || h.RDP.Clipboard || len(h.RDP.USB) != 0 {
		t.Fatalf("a shared record set own settings: %+v", h)
	}
}

func TestTeamNameClash(t *testing.T) {
	one, two, _ := team(t)
	one.save(t, 0, hosts.SharedHost{Name: "web", Hostname: "10.0.0.1"})
	two.save(t, 0, hosts.SharedHost{Name: "web", Hostname: "10.0.0.2"})
	one.sync(t)
	two.sync(t)
	one.sync(t)
	for _, m := range []*member{one, two} {
		list, err := m.store.List(teamVault)
		if err != nil || len(list) != 2 {
			t.Fatalf("%+v, %v", list, err)
		}
		m.byName(t, "web")
		m.byName(t, "web (2)")
	}
}
