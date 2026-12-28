package sshcmd

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// No ssh command of any kind is built for a team host that changed, until the member approves it.
func TestChangedTeamHostRefused(t *testing.T) {
	store, err := hosts.Open(filepath.Join(t.TempDir(), "hosts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	teams, err := hosts.OpenTeams(filepath.Join(t.TempDir(), "teams.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer teams.Close()
	id, _, err := teams.SaveShared("v", 0, hosts.SharedHost{Name: "web", Hostname: "10.0.0.1", User: "deploy"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := teams.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := teams.SaveOwn(id, hosts.Own{User: "me", IdentityFile: "/keys/work"}, h.Target); err != nil {
		t.Fatal(err)
	}
	r := Resolver{Store: store, Teams: teams, ControlDir: t.TempDir()}
	cmd, err := r.HostCommand(id)
	if err != nil {
		t.Fatal(err)
	}
	if args := strings.Join(cmd.Args, " "); !strings.HasSuffix(args, "-p 22 -l me -i /keys/work -- 10.0.0.1") {
		t.Fatalf("args: %s", args)
	}

	if _, _, err := teams.SaveShared("v", id, hosts.SharedHost{Name: "web", Hostname: "6.6.6.6", User: "deploy"}); err != nil {
		t.Fatal(err)
	}
	f := DynamicForward(1080)
	for name, build := range map[string]func() error{
		"HostCommand":    func() error { _, err := r.HostCommand(id); return err },
		"HostCommandAs":  func() error { _, err := r.HostCommandAs(id, "root"); return err },
		"HostRemote":     func() error { _, err := r.HostRemote(id, ""); return err },
		"KeyTestRemote":  func() error { _, err := r.KeyTestRemote(id, "", "", "/keys/work"); return err },
		"TunnelCommand":  func() error { _, err := r.TunnelCommand(id, f); return err },
		"ControlCommand": func() error { _, err := r.ControlCommand(id, "forward", f); return err },
		"Endpoint":       func() error { _, err := r.Endpoint(context.Background(), id); return err },
	} {
		var changed *hosts.TargetChangedError
		if err := build(); !errors.As(err, &changed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if h, err = teams.Get(id); err != nil {
		t.Fatal(err)
	}
	if err := teams.Approve(id, h.Target); err != nil {
		t.Fatal(err)
	}
	if cmd, err = r.HostCommand(id); err != nil || !slices.Contains(cmd.Args, "6.6.6.6") {
		t.Fatalf("after approval: %v", err)
	}
}
