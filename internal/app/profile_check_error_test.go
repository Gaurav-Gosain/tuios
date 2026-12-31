package app

import (
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestSimpleProfileStopsIfTheCheckFails(t *testing.T) {
	path := useTempConfig(t)
	put := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const original = "[appearance]\ndockbar_position = 'top'\n"
	put(original)
	cfg, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	m := NewOS(OSOptions{UserConfig: cfg})
	put("[")
	msg := m.turnOnSimple()().(simpleOverridesMsg)
	if msg.err == nil {
		t.Fatal("The check missed the broken file.")
	}
	put(original)
	if cmd := m.handleSimpleOverrides(msg); cmd != nil || m.UserConfig.Simple() {
		t.Fatal("The failed check started a profile change.")
	}
	if n := len(m.Notifications); n == 0 || !strings.Contains(m.Notifications[n-1].Message, "cannot check your settings") {
		t.Fatal("The check did not explain how to retry.")
	}
	m.handleSimpleOverrides(m.turnOnSimple()().(simpleOverridesMsg))
	if !m.SimpleAskOpen() {
		t.Fatal("The next request missed the restored override.")
	}
}
