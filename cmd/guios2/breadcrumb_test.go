//go:build linux || darwin

package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestLongSessionStaysInToolbar(t *testing.T) {
	a := newApp(appOptions{Prefs: testPrefs(), Config: config.DefaultConfig(), LocalName: "Local", Quit: func() {}})
	defer a.Detach()
	slot.Register(slot.Terminal, nil)
	slot.Register(slot.Browser, nil)
	state := benchMockState()
	name := strings.Repeat("Long session name ", 8)
	state.Sessions[0].Name = name
	a.st.Apply(state)
	a.st.Conn.Set(store.Conn{Phase: store.Connected})
	a.sh.SidebarShown.Set(false)
	tt := ui.NewTester(a.View, 444, 400)
	defer tt.Close()
	for _, page := range []string{"agents", "files", "review", "preview", "compare"} {
		if page == "compare" {
			a.openCompare()
		}
		a.mode.Set(page)
		tt.Frame()
		r, ok := tt.Find(name)
		if !ok || r.Y < 0 || r.Y+r.H > theme.TopBar || r.H > 24 {
			t.Errorf("%s name %v found=%v", page, r, ok)
		}
		if page == "review" {
			b, found := tt.Find("Compare")
			if !found || b.X+b.W > 444 {
				t.Errorf("compare action %v", b)
			}
		}
	}
}
