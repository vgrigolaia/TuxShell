package applock

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework AppKit
#import <Foundation/Foundation.h>
#import <AppKit/AppKit.h>

extern void tsScreenLocked(void);

// The screen lock is announced on the distributed notification center; sleep and switching to another user on the
// workspace's. Blocks run on the main queue, which the app's run loop serves.
static void tsWatchScreen(void) {
	NSOperationQueue *q = [NSOperationQueue mainQueue];
	[[NSDistributedNotificationCenter defaultCenter] addObserverForName:@"com.apple.screenIsLocked" object:nil queue:q
	                                                         usingBlock:^(NSNotification *n) { tsScreenLocked(); }];
	NSNotificationCenter *ws = [[NSWorkspace sharedWorkspace] notificationCenter];
	[ws addObserverForName:NSWorkspaceWillSleepNotification object:nil queue:q
	            usingBlock:^(NSNotification *n) { tsScreenLocked(); }];
	[ws addObserverForName:NSWorkspaceSessionDidResignActiveNotification object:nil queue:q
	            usingBlock:^(NSNotification *n) { tsScreenLocked(); }];
}
*/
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
