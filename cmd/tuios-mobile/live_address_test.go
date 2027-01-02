package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// TestLiveTypeAnAddress: a person types the address of a machine and adds the
// line and the table that the page shows by hand. Then they look at Settings.
func TestLiveTypeAnAddress(t *testing.T) {
	for _, d := range []struct {
		name string
		w, h float32
	}{{"phone", 393, 852}, {"tablet", 1280, 800}} {
		t.Run(d.name, func(t *testing.T) {
			f := startFirstUse(t, d.w, d.h)
			f.draw()
			f.click("Type an address, Connect with SSH or tuios://")
			f.says("Let this device in")
			f.shot("a1-page")
			f.types("Address", f.addr)
			f.click("Connect")
			f.rest()
			t.Logf("no user: %q", f.tt.Texts())
			f.types("User", "me")
			f.click("Connect")
			f.until("an answer", func() bool { return !f.tt.HasText("Connecting") })
			t.Logf("no key: %q", f.tt.Texts())
			f.shot("a2-no-key")

			line, table := "", ""
			for _, s := range f.tt.Texts() {
				if strings.HasPrefix(s, "command=") {
					line = s
				}
				if strings.HasPrefix(s, "[hosts.phone]") {
					table = s
				}
			}
			if err := os.WriteFile(filepath.Join(f.base, "authorized_keys"), []byte(line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			f.click("Connect")
			f.until("an answer", func() bool { return !f.tt.HasText("Connecting") })
			t.Logf("with the line: %q", f.tt.Texts())
			f.shot("a3-line")

			path := strings.TrimSpace(f.must("config", "path"))
			if !strings.HasPrefix(path, f.base) {
				t.Fatalf("the config is %q", path)
			}
			had, _ := os.ReadFile(path)
			if err := os.WriteFile(path, append(had, "\n"+table+"\n"...), 0o600); err != nil {
				t.Fatal(err)
			}
			f.must("config", "apply")
			f.click("Connect")
			f.until("the machine is up", func() bool {
				ms := f.b.Snapshot().Machines
				return len(ms) == 1 && ms[0].Up()
			})
			f.rest()
			t.Logf("connected: %q", f.tt.Texts())
			f.shot("a4-after")
			f.tt.Key(ui.Ctrl, ui.KeyComma)
			f.rest()
			t.Logf("settings: %q", f.tt.Texts())
			f.shot("a5-settings")
			f.down("Notifications, Off")
			f.rest()
			f.shot("a6-notifications")
			f.tt.Back()
			f.rest()
			f.down("Keyboard shortcuts, All on")
			f.rest()
			f.shot("a7-shortcuts")
		})
	}
}

func (f *firstUse) down(name string) {
	f.t.Helper()
	for range 12 {
		at, _ := f.tt.AccessNamed(name)
		if f.tt.Click(name) == nil {
			return
		}
		f.tt.Scroll(ui.Point{X: at.Bounds.X + 40, Y: 400}, 0, 160)
		f.rest()
	}
	at, ok := f.tt.AccessNamed(name)
	f.shot("no-click")
	f.t.Fatalf("%s is not in reach: %v %v", name, at.Bounds, ok)
}
