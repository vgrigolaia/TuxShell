package applock

import (
	"context"
	"crypto/rand"
	"errors"
)

// thisRun stands in for the boot id, so "ask once per login" asks at each start for now. (A fixed value would keep the
// app open after a restart.)
var thisRun = rand.Text()

func bootID() string { return thisRun }

// systemUnlockKind: Windows Hello isn't supported yet, so only the lock password opens the app.
func systemUnlockKind() string { return "" }

func systemAuth(context.Context) error { return errors.ErrUnsupported }

// watchScreen doesn't notice the lock screen or sleep yet.
func watchScreen(ctx context.Context, _ func()) { <-ctx.Done() }
