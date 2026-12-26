package applock

// void tsWatchScreen(void); // defined in system_darwin.go
import "C"

import (
	"context"
	"sync"
)

var (
	screenMu     sync.Mutex
	screenOnLock func()
	screenOnce   sync.Once
)

//export tsScreenLocked
func tsScreenLocked() {
	screenMu.Lock()
	f := screenOnLock
	screenMu.Unlock()
	if f != nil {
		go f() // never block the main thread
	}
}

// watchScreen locks on the Mac's screen lock, sleep and fast user switching until ctx ends.
func watchScreen(ctx context.Context, onLock func()) {
	screenMu.Lock()
	screenOnLock = onLock
	screenMu.Unlock()
	screenOnce.Do(func() { C.tsWatchScreen() })
	<-ctx.Done()
	screenMu.Lock()
	screenOnLock = nil
	screenMu.Unlock()
}
