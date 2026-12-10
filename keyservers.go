package main

import (
	"context"

	"github.com/vgrigolaia/tuxshell/internal/files"
	"github.com/vgrigolaia/tuxshell/internal/keygen"
	"github.com/vgrigolaia/tuxshell/internal/sshcmd"
)

// keyServers lets the key generator add keys to servers and test them.
type keyServers struct {
	auth     files.Authorizer
	resolver sshcmd.Resolver
}

func (k keyServers) Authorize(ctx context.Context, loc files.Location, line string) (bool, error) {
	return k.auth.Add(ctx, loc, line)
}

func (k keyServers) KeyTest(loc files.Location, keyFile string) (keygen.Runner, error) {
	if loc.Kind == "host" {
		return k.resolver.KeyTestRemote(loc.HostID, loc.User, "", keyFile)
	}
	return k.resolver.KeyTestRemote(0, "", loc.Target, keyFile)
}
