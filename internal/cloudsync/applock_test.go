package cloudsync

import (
	"context"
	"errors"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/applock"
)

// While the app lock is on and locked, the sync page can't sign in, sync, or read or write the Emergency Kit.
func TestLockedRefusesSync(t *testing.T) {
	dir := t.TempDir()
	lock := applock.NewService(dir, dir, nil)
	if err := lock.Enable("hunter22", applock.DefaultOptions); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Disable("hunter22") })
	lock.Lock()
	a := newInstall(t, &memKeyring{m: map[string]string{}})
	ctx := context.Background()
	for name, err := range map[string]error{
		"SignUp":  a.svc.SignUp(ctx, "", "ana@example.com", testPass),
		"SignIn":  a.svc.SignIn(ctx, "", "ana@example.com", testPass, "key"),
		"SyncNow": a.svc.SyncNow(ctx),
		"Focused": a.svc.Focused(ctx),
		"SignOut": a.svc.SignOut(ctx),

		"ChangePassword":      a.svc.ChangePassword(ctx, testPass, testPass),
		"RequestPasswordCode": a.svc.RequestPasswordCode(ctx),
		"ResetPassword":       a.svc.ResetPassword(ctx, "123456", testPass),

		"AddEmail":         a.svc.AddEmail(ctx, "work@corp.example"),
		"VerifyAddedEmail": a.svc.VerifyAddedEmail(ctx, "123456"),
		"RemoveEmail":      a.svc.RemoveEmail(ctx, "work@corp.example"),
	} {
		if !errors.Is(err, applock.ErrLocked) {
			t.Errorf("%s while locked: %v", name, err)
		}
	}
	teams := NewTeamService(a.svc)
	for name, err := range map[string]error{
		"Offer": teams.Offer(ctx, "team", "acc"), "AcceptOffer": teams.AcceptOffer(ctx, "team"),
		"DropOffer": teams.DropOffer(ctx, "team"), "FinishOffer": teams.FinishOffer(ctx, "team", "acc"),
	} {
		if !errors.Is(err, applock.ErrLocked) {
			t.Errorf("%s while locked: %v", name, err)
		}
	}
	if _, err := teams.Activity("team"); !errors.Is(err, applock.ErrLocked) {
		t.Errorf("Activity while locked: %v", err)
	}
	if _, err := a.svc.SaveEmergencyKit(); !errors.Is(err, applock.ErrLocked) {
		t.Errorf("SaveEmergencyKit while locked: %v", err)
	}
	if _, err := a.svc.LoadEmergencyKit(); !errors.Is(err, applock.ErrLocked) {
		t.Errorf("LoadEmergencyKit while locked: %v", err)
	}
	if err := lock.Unlock("hunter22"); err != nil {
		t.Fatal(err)
	}
}
