package updates

import (
	"bufio"
	"strings"
	"testing"
)

func TestPrettyName(t *testing.T) {
	in := "NAME=\"Fedora Linux\"\nVERSION_ID=43\nPRETTY_NAME=\"Fedora Linux 43 (Workstation Edition)\"\n"
	if got := prettyName(bufio.NewScanner(strings.NewReader(in))); got != "Fedora Linux 43 (Workstation Edition)" {
		t.Fatalf("prettyName = %q", got)
	}
	if got := prettyName(bufio.NewScanner(strings.NewReader("NAME=x\n"))); got != "" {
		t.Fatalf("prettyName without PRETTY_NAME = %q", got)
	}
}

func TestInstallKind(t *testing.T) {
	for _, c := range []struct{ exe, repo, want string }{
		{Installed, "dnf", "dnf repository"},
		{Installed, "", ".deb/.rpm package"},
		{"/home/u/src/tuxshell/bin/tuxshell", "", "other (built from source?)"},
	} {
		if got := installKind(c.exe, c.repo); got != c.want {
			t.Errorf("installKind(%q, %q) = %q, want %q", c.exe, c.repo, got, c.want)
		}
	}
}
