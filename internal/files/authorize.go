package files

import (
	"bytes"
	"context"
	"errors"
	"strings"
)

// Authorizer adds public keys to a server's ~/.ssh/authorized_keys over the
// shared connection. It is deliberately not part of the bound Service: only
// Go (keygen, with a key it read from ~/.ssh) decides which line is added.
type Authorizer struct{ s *Service }

// NewAuthorizer reaches servers through remotes, like the Files panel.
func NewAuthorizer(remotes Remotes) Authorizer { return Authorizer{&Service{remotes: remotes}} }

// authorizeScript appends line unless a key with the same type and data
// (comment ignored) is already there. It never rewrites the file.
func authorizeScript(id, line string) string {
	return `cd || exit 1
umask 077
mkdir -p .ssh || exit 1
f=.ssh/authorized_keys
if [ -f "$f" ] && grep -qF -- ` + quote(id) + ` "$f"; then echo present; exit 0; fi
if [ -s "$f" ] && [ -n "$(tail -c 1 "$f")" ]; then echo >> "$f" || exit 1; fi
printf '%s\n' ` + quote(line) + ` >> "$f" || exit 1
command -v restorecon >/dev/null 2>&1 && restorecon -F .ssh "$f" >/dev/null 2>&1
echo added`
}

// Add appends the public key line to loc's authorized_keys. added is false
// when the key was already there.
func (a Authorizer) Add(ctx context.Context, loc Location, line string) (added bool, err error) {
	if loc.Kind == "local" {
		return false, errors.New("choose a server, not this computer")
	}
	b, err := a.s.backend(loc)
	if err != nil {
		return false, err
	}
	r, ok := b.(remote)
	if !ok {
		return false, errors.New("choose a server, not this computer")
	}
	return authorize(ctx, r, line)
}

func authorize(ctx context.Context, r remote, line string) (bool, error) {
	f := strings.Fields(line)
	if len(f) < 2 || strings.ContainsAny(line, "\r\n\x00") || strings.HasPrefix(line, "-") {
		return false, errors.New("not a public key")
	}
	var out bytes.Buffer
	if err := r.run(ctx, authorizeScript(f[0]+" "+f[1], line), nil, &out); err != nil {
		return false, err
	}
	switch strings.TrimSpace(out.String()) {
	case "added":
		return true, nil
	case "present":
		return false, nil
	}
	return false, errors.New("the server gave an unexpected answer")
}
