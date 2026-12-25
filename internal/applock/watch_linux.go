package applock

import (
	"context"
	"os"

	"github.com/godbus/dbus/v5"
)

// watchScreen calls onLock when the desktop's screen locker turns on (GNOME, KDE and others that implement
// org.freedesktop.ScreenSaver), when logind asks the session to lock, and before the computer sleeps. Whatever isn't
// available (no system bus, a desktop without a screen saver service, the Flatpak without the permission) is skipped.
func watchScreen(ctx context.Context, onLock func()) {
	ch := make(chan *dbus.Signal, 8)
	if conn, err := dbus.ConnectSessionBus(); err == nil {
		defer func() { _ = conn.Close() }()
		for _, iface := range []string{"org.gnome.ScreenSaver", "org.freedesktop.ScreenSaver"} {
			_ = conn.AddMatchSignal(dbus.WithMatchInterface(iface), dbus.WithMatchMember("ActiveChanged"))
		}
		conn.Signal(ch)
	}
	if conn, err := dbus.ConnectSystemBus(); err == nil {
		defer func() { _ = conn.Close() }()
		_ = conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.login1.Manager"), dbus.WithMatchMember("PrepareForSleep"))
		var session dbus.ObjectPath
		mgr := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1")
		if mgr.CallWithContext(ctx, "org.freedesktop.login1.Manager.GetSessionByPID", 0, uint32(os.Getpid())).Store(&session) == nil {
			_ = conn.AddMatchSignal(dbus.WithMatchObjectPath(session), dbus.WithMatchInterface("org.freedesktop.login1.Session"),
				dbus.WithMatchMember("Lock"))
		}
		conn.Signal(ch)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case sig, ok := <-ch:
			if !ok {
				return
			}
			if locks(sig) {
				onLock()
			}
		}
	}
}

// locks tells the signals that mean "lock now" from the ones that mean "unlocked" or "woke up".
func locks(sig *dbus.Signal) bool {
	switch sig.Name {
	case "org.gnome.ScreenSaver.ActiveChanged", "org.freedesktop.ScreenSaver.ActiveChanged", "org.freedesktop.login1.Manager.PrepareForSleep":
		on, ok := firstBool(sig.Body)
		return ok && on
	case "org.freedesktop.login1.Session.Lock":
		return true
	}
	return false
}

func firstBool(body []any) (bool, bool) {
	if len(body) == 0 {
		return false, false
	}
	b, ok := body[0].(bool)
	return b, ok
}
