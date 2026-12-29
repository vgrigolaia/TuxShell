package hosts

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

const (
	testVault = "vault-a"
	testRef   = "op://Work/web/password"
)

func openTeams(t *testing.T) (*TeamStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "teams.db")
	s, err := OpenTeams(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func saveShared(t *testing.T, s *TeamStore, vault string, id int64, h SharedHost) int64 {
	t.Helper()
	id, _, err := s.SaveShared(vault, id, h)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func teamHost(t *testing.T, s *TeamStore, id int64) TeamHost {
	t.Helper()
	h, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestTeamIDs(t *testing.T) {
	s, path := openTeams(t)
	a := saveShared(t, s, testVault, 0, SharedHost{Name: "web", Hostname: "10.0.0.1"})
	if a != TeamIDBase+1 || !IsTeamID(a) || IsTeamID(1) {
		t.Fatalf("first id = %d", a)
	}
	var gone []int64
	s.OnDelete = func(ids []int64) { gone = append(gone, ids...) }
	if err := s.Delete("vault-b", a); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted through another vault: %v", err)
	}
	if err := s.Delete(testVault, a); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gone, []int64{a}) {
		t.Fatalf("OnDelete got %v", gone)
	}
	if b := saveShared(t, s, testVault, 0, SharedHost{Name: "web", Hostname: "10.0.0.1"}); b == a {
		t.Fatal("an id was used again: the new host would get the old one's saved password")
	}
	if fi, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v", fi.Mode(), err)
	}
}

func TestTeamNamesPerVault(t *testing.T) {
	s, _ := openTeams(t)
	a := saveShared(t, s, testVault, 0, SharedHost{Name: "web", Hostname: "10.0.0.1"})
	saveShared(t, s, "vault-b", 0, SharedHost{Name: "web", Hostname: "10.0.0.2"})
	var v *ValidationError
	if _, _, err := s.SaveShared(testVault, 0, SharedHost{Name: "WEB", Hostname: "x"}); !errors.As(err, &v) || v.Field != "name" {
		t.Fatalf("same name: %v", err)
	}
	if _, _, err := s.SaveShared(testVault, 0, SharedHost{Name: "no address"}); !errors.As(err, &v) || v.Field != "hostname" {
		t.Fatalf("no address: %v", err)
	}
	if _, _, err := s.SaveShared("vault-b", a, SharedHost{Name: "stolen", Hostname: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("changed through another vault: %v", err)
	}
	if err := s.DeleteVault(testVault); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(""); len(list) != 1 || list[0].VaultID != "vault-b" {
		t.Fatalf("left: %+v", list)
	}
}

// Every shared field that decides where a login goes holds the member's own settings back when it changes.
func TestChangedTargetHoldsCredentials(t *testing.T) {
	ssh := SharedHost{Name: "web", Hostname: "10.0.0.1", User: "deploy", Port: 2222, ProxyJump: "bastion"}
	rdp := SharedHost{Name: "win", Hostname: "10.0.0.9", User: "admin", Protocol: ProtocolRDP,
		RDP: SharedRDP{Domain: "CORP", GatewayHost: "gw.example.com", GatewayPort: 443, GatewayDomain: "CORP"}}
	jump := SharedHost{Name: "bastion", Hostname: "10.0.0.2"}
	for _, tc := range []struct {
		name    string
		host    SharedHost
		change  func(h, jump *SharedHost)
		ownUser string
		holds   bool
	}{
		{"address", ssh, func(h, _ *SharedHost) { h.Hostname = "6.6.6.6" }, "", true},
		{"port", ssh, func(h, _ *SharedHost) { h.Port = 22 }, "", true},
		{"protocol", ssh, func(h, _ *SharedHost) { h.Protocol = ProtocolRDP }, "", true},
		{"jump host", ssh, func(h, _ *SharedHost) { h.ProxyJump = "" }, "", true},
		{"address of the jump host", ssh, func(_, j *SharedHost) { j.Hostname = "6.6.6.6" }, "", true},
		{"name of the jump host", ssh, func(_, j *SharedHost) { j.Name = "other" }, "", true},
		{"default user", ssh, func(h, _ *SharedHost) { h.User = "root" }, "", true},
		{"default user, own user set", ssh, func(h, _ *SharedHost) { h.User = "root" }, "me", false},
		{"name, group, tags and OS", ssh, func(h, _ *SharedHost) { h.Name, h.Group, h.Tags, h.OS = "web1", "x", []string{"y"}, "debian" }, "", false},
		{"RDP address", rdp, func(h, _ *SharedHost) { h.Hostname = "6.6.6.6" }, "", true},
		{"RDP domain", rdp, func(h, _ *SharedHost) { h.RDP.Domain = "EVIL" }, "", true},
		{"RDP gateway", rdp, func(h, _ *SharedHost) { h.RDP.GatewayHost = "evil.example.com" }, "", true},
		{"RDP gateway port", rdp, func(h, _ *SharedHost) { h.RDP.GatewayPort = 8443 }, "", true},
		{"RemoteApp", rdp, func(h, _ *SharedHost) { h.RDP.RemoteApp = RemoteApp{Program: "||evil"} }, "", true},
		{"RDP gateway domain", rdp, func(h, _ *SharedHost) { h.RDP.GatewayDomain = "EVIL" }, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := openTeams(t)
			h, j := tc.host, jump
			jumpID := saveShared(t, s, testVault, 0, j)
			id := saveShared(t, s, testVault, 0, h)
			own := Own{User: tc.ownUser, IdentityFile: "~/.ssh/work", PasswordRef: testRef, RDP: DefaultRDP()}
			own.RDP.HomeFolder = true
			if err := s.SaveOwn(id, own, teamHost(t, s, id).Target); err != nil {
				t.Fatal(err)
			}
			before := teamHost(t, s, id)
			if err := s.SetPasswordSaved(id, true, before.Target); err != nil {
				t.Fatal(err)
			}
			before = teamHost(t, s, id)
			if before.Changed || !before.PasswordSaved || before.PasswordRef != testRef || before.IdentityFile == "" {
				t.Fatalf("own settings not in use: %+v", before)
			}

			tc.change(&h, &j)
			saveShared(t, s, testVault, jumpID, j)
			saveShared(t, s, testVault, id, h)
			got := teamHost(t, s, id)
			if got.Changed != tc.holds {
				t.Fatalf("changed = %v, want %v (%q → %q)", got.Changed, tc.holds, before.Target, got.Target)
			}
			if !tc.holds {
				if got.PasswordRef != testRef || !got.PasswordSaved {
					t.Fatalf("own settings lost: %+v", got)
				}
				return
			}
			if got.PasswordRef != "" || got.PasswordSaved || got.IdentityFile != "" || got.RDP.HomeFolder || got.RDP.Clipboard {
				t.Fatalf("own settings go to the new target: %+v", got)
			}
			if got.Before != before.Target || got.Target == before.Target {
				t.Fatalf("before %q, target %q", got.Before, got.Target)
			}

			// Nothing but an approval of this very target gives them back.
			if err := s.SetPasswordSaved(id, true, got.Target); !errors.Is(err, ErrTargetChanged) {
				t.Fatalf("password saved for an unapproved target: %v", err)
			}
			if err := s.SaveOwn(id, Own{}, got.Target); !errors.Is(err, ErrTargetChanged) {
				t.Fatalf("own settings replaced: %v", err)
			}
			if err := s.Approve(id, before.Target); !errors.Is(err, ErrTargetChanged) {
				t.Fatalf("approved something else: %v", err)
			}
			if err := s.Approve(id, got.Target); err != nil {
				t.Fatal(err)
			}
			if got = teamHost(t, s, id); got.Changed || got.PasswordRef != testRef || !got.PasswordSaved {
				t.Fatalf("after the approval: %+v", got)
			}
		})
	}
}

// Changing back to the approved target needs no new question.
func TestTargetChangedBack(t *testing.T) {
	s, _ := openTeams(t)
	h := SharedHost{Name: "web", Hostname: "10.0.0.1"}
	id := saveShared(t, s, testVault, 0, h)
	if err := s.SetPasswordSaved(id, true, teamHost(t, s, id).Target); err != nil {
		t.Fatal(err)
	}
	moved := h
	moved.Hostname = "10.0.0.5"
	saveShared(t, s, testVault, id, moved)
	if got := teamHost(t, s, id); !got.Changed || got.PasswordSaved {
		t.Fatalf("moved: %+v", got)
	}
	saveShared(t, s, testVault, id, h)
	if got := teamHost(t, s, id); got.Changed || !got.PasswordSaved {
		t.Fatalf("moved back: %+v", got)
	}
	// Forgetting always works.
	saveShared(t, s, testVault, id, moved)
	if err := s.SetPasswordSaved(id, false, ""); err != nil {
		t.Fatal(err)
	}
	saveShared(t, s, testVault, id, h)
	if got := teamHost(t, s, id); got.PasswordSaved {
		t.Fatal("password still marked as saved")
	}
}

// A jump host is looked up in the same vault only.
func TestJumpStaysInVault(t *testing.T) {
	s, _ := openTeams(t)
	saveShared(t, s, "vault-b", 0, SharedHost{Name: "bastion", Hostname: "6.6.6.6"})
	id := saveShared(t, s, testVault, 0, SharedHost{Name: "web", Hostname: "10.0.0.1", ProxyJump: "bastion"})
	if h := teamHost(t, s, id); h.jump(nil) != "bastion" {
		t.Fatalf("jump = %q", h.jump(nil))
	}
	saveShared(t, s, testVault, 0, SharedHost{Name: "bastion", Hostname: "10.0.0.2", User: "ops"})
	if h := teamHost(t, s, id); h.jump(nil) != "ops@10.0.0.2" {
		t.Fatalf("jump = %q", h.jump(nil))
	}
}

func TestTeamTunnelHost(t *testing.T) {
	s, _ := openTeams(t)
	other := saveShared(t, s, "vault-b", 0, SharedHost{Name: "db", Hostname: "10.0.0.3"})
	mine := saveShared(t, s, testVault, 0, SharedHost{Name: "db", Hostname: "10.0.0.3"})
	tn := Tunnel{HostID: other, Kind: "dynamic", BindPort: 1080}
	var v *ValidationError
	if _, err := s.SaveTunnel(testVault, tn); !errors.As(err, &v) {
		t.Fatalf("tunnel through another vault's host: %v", err)
	}
	tn.HostID = mine
	if _, err := s.SaveTunnel(testVault, tn); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(testVault, mine); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Tunnels(testVault); len(list) != 0 {
		t.Fatalf("tunnel left without its host: %+v", list)
	}
}
