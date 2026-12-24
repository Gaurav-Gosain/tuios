package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
)

func TestMachineMemoryFigure(t *testing.T) {
	for _, tc := range []struct {
		pct  float64
		want string
	}{{0, "N/A"}, {42.6, "43%"}} {
		a := &App{usageOpen: true, usage: &usageView{cores: 4, loadOK: true, memPct: tc.pct}}
		tt := ui.NewTester(func(c *ui.Context) { a.usagePanel(c, paletteFor(c)) }, 320, 400)
		tt.Frame()
		if !tt.HasText(tc.want) || tt.HasText("0%") {
			t.Errorf("memory %g: got %q, want %s", tc.pct, tt.Texts(), tc.want)
		}
	}
}

func TestMachineMemoryAvailability(t *testing.T) {
	known, unknown := &usageView{memPct: 0.4}, &usageView{}
	if draw, _ := usageChanged(known, unknown); !draw {
		t.Fatal("missing memory sample did not restore N/A")
	}
}
