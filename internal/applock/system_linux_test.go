package applock

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestProcessSubject(t *testing.T) {
	got := processSubject()
	pid, start, ok := strings.Cut(got, ",")
	if pid != strconv.Itoa(os.Getpid()) || !ok {
		t.Fatalf("subject %q", got)
	}
	if n, err := strconv.ParseUint(start, 10, 64); err != nil || n == 0 {
		t.Fatalf("start time %q", start)
	}
}
