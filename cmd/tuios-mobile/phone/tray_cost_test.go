package phone

import "testing"

// TestTrayReusesActions checks that opening a tray once builds all of its actions.
func TestTrayReusesActions(t *testing.T) {
	for _, only := range []bool{false, true} {
		b := &barView{a: New(&artBackend{}, Hooks{}, Settings{OnlyTerminals: only})}
		for _, tr := range []tray{trayActions, trayPrefix, trayActions} {
			acts := b.acts(tr)
			last := "Close pane"
			if tr == trayActions {
				last = "Prefix"
				if only {
					last = "Key order"
				}
			}
			if len(acts) == 0 || acts[len(acts)-1].label != last {
				t.Fatal("The actions do not match the tray.")
			}
			if n := testing.AllocsPerRun(10, func() { b.acts(tr) }); n != 0 {
				t.Fatalf("Reading the same actions made %.0f allocations.", n)
			}
		}
	}
}
