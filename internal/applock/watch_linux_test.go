package applock

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestScreenSignals(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []any
		want bool
	}{
		{"org.gnome.ScreenSaver.ActiveChanged", []any{true}, true},
		{"org.gnome.ScreenSaver.ActiveChanged", []any{false}, false},
		{"org.freedesktop.ScreenSaver.ActiveChanged", []any{true}, true},
		{"org.freedesktop.login1.Manager.PrepareForSleep", []any{true}, true},
		{"org.freedesktop.login1.Manager.PrepareForSleep", []any{false}, false},
		{"org.freedesktop.login1.Session.Lock", nil, true},
		{"org.freedesktop.login1.Session.Unlock", nil, false},
	} {
		if got := locks(&dbus.Signal{Name: tc.name, Body: tc.body}); got != tc.want {
			t.Errorf("%s %v = %v", tc.name, tc.body, got)
		}
	}
}
