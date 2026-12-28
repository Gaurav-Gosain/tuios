package phone

import "testing"

func TestTrayReusesActions(t *testing.T) {
	b := &barView{a: &App{}}
	for _, tr := range []tray{trayActions, trayPrefix, trayActions} {
		acts := b.acts(tr)
		if len(acts) == 0 || (acts[len(acts)-1].label == "Prefix") != (tr == trayActions) {
			t.Fatal("The actions do not match the tray.")
		}
		if n := testing.AllocsPerRun(10, func() { b.acts(tr) }); n != 0 {
			t.Fatalf("Reading the same actions made %.0f allocations.", n)
		}
	}
}
