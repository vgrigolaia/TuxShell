package applock

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework LocalAuthentication
#import <Foundation/Foundation.h>
#import <LocalAuthentication/LocalAuthentication.h>
#include <stdlib.h>

static int tsCanAuth(void) {
	@autoreleasepool {
		LAContext *c = [[LAContext alloc] init];
		return [c canEvaluatePolicy:LAPolicyDeviceOwnerAuthentication error:nil] ? 1 : 0;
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
*/
import "C"

import (
	"context"
	"errors"
	"unsafe"
)

// Unlocking with Touch ID or the Mac's login password (LocalAuthentication, "device owner" policy).

func systemUnlockKind() string {
	if C.tsCanAuth() == 1 {
		return SystemTouchID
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
		return errors.New("Touch ID or the Mac's password wasn't confirmed")
	}
}
