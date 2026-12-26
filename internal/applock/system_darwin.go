package applock

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework LocalAuthentication -framework AppKit
#import <Foundation/Foundation.h>
#import <AppKit/AppKit.h>
#import <LocalAuthentication/LocalAuthentication.h>
#include <stdlib.h>

// 2 Touch ID (or the password), 1 only the Mac's password, 0 neither.
static int tsCanAuth(void) {
	@autoreleasepool {
		LAContext *c = [[LAContext alloc] init];
		if (![c canEvaluatePolicy:LAPolicyDeviceOwnerAuthentication error:nil]) {
			return 0;
		}
		return [c canEvaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics error:nil] ? 2 : 1;
	}
}

// 0 confirmed, 1 refused or failed, 3 cancelled.
static int tsAuth(const char *reason) {
	@autoreleasepool {
		__block int result = 1;
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		LAContext *c = [[LAContext alloc] init];
		[c evaluatePolicy:LAPolicyDeviceOwnerAuthentication
		  localizedReason:[NSString stringWithUTF8String:reason]
		            reply:^(BOOL ok, NSError *err) {
			if (ok) {
				result = 0;
			} else if (err.code == LAErrorUserCancel || err.code == LAErrorSystemCancel || err.code == LAErrorAppCancel) {
				result = 3;
			}
			dispatch_semaphore_signal(done);
		}];
		dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
		return result;
	}
}
extern void tsScreenLocked(void); // Go, watch_darwin.go

// The screen lock is announced on the distributed notification center; sleep and switching to another user on the
// workspace's. Blocks run on the main queue, which the app's run loop serves. Defined here, not in watch_darwin.go:
// a file with //export may only declare C functions in its preamble.
void tsWatchScreen(void) {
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
	"errors"
	"unsafe"
)

// Unlocking with Touch ID or the Mac's login password (LocalAuthentication, "device owner" policy).

func systemUnlockKind() string {
	switch C.tsCanAuth() {
	case 2:
		return SystemTouchID
	case 1:
		return SystemLogin // the Mac's password only (no Touch ID, or none set up)
	}
	return ""
}

func systemAuth(_ context.Context) error {
	reason := C.CString("unlock TuxShell")
	defer C.free(unsafe.Pointer(reason))
	switch C.tsAuth(reason) {
	case 0:
		return nil
	case 3:
		return errSystemCancelled
	default:
		return errors.New("the Mac's login wasn't confirmed")
	}
}
