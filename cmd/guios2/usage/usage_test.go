package usage

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func reply(cpu float64, mem float64) *Reply {
	r := &Reply{Supported: true}
	r.Machine.Cores, r.Machine.Load1, r.Machine.MemPct, r.Machine.LoadOK = 8, 2.4, mem, true
	r.Panes = append(r.Panes, struct {
		Session string  `json:"session"`
		Window  string  `json:"window"`
		CPU     float64 `json:"cpu_pct"`
		RSS     int64   `json:"rss"`
		Procs   int     `json:"procs"`
	}{"w1", "p1", cpu, 300 << 20, 2})
	return r
}

func TestAQuietReadingDrawsNothing(t *testing.T) {
	a := next(reply(0.3, 41), nil)
	if draw, _ := changed(nil, a); !draw {
		t.Fatal("the first reading did not draw")
	}
	b := next(reply(0.4, 41.2), a)
	if draw, busy := changed(a, b); draw || busy {
		t.Fatalf("a quiet reading drew %v, busy %v", draw, busy)
	}
	c := next(reply(35, 41), b)
	if draw, busy := changed(b, c); !draw || !busy {
		t.Fatalf("a busy pane drew %v, busy %v", draw, busy)
	}
	if len(c.panes[paneKey("w1", "p1")].cpu) != 3 {
		t.Fatal("the pane history did not grow")
	}
}

func TestTextOfFigures(t *testing.T) {
	for _, c := range []struct {
		got, want string
	}{{cpuText(0.34), "0.3%"}, {cpuText(12.6), "13%"}, {bytesText(300 << 20), "300 MB"}, {bytesText(3 << 29), "1.5 GB"}} {
		if c.got != c.want {
			t.Fatalf("got %q, want %q", c.got, c.want)
		}
	}
}

func setup(t *testing.T) (*Usage, *ui.Tester) {
	u := New(Deps{Read: func(*Reply) error { return nil }, Post: func(fn func()) { fn() }})
	tt := ui.NewTester(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		u.View()
	}, 900, 600)
	t.Cleanup(tt.Close)
	return u, tt
}

func TestThePanelShowsTheMachine(t *testing.T) {
	u, tt := setup(t)
	u.Shown.Set(true)
	tt.Frame()
	if !tt.HasText(locales.UsageReading()) {
		t.Fatal("no reading message before the first reading")
	}
	var v *View
	for _, m := range []float64{40, 44, 47, 41} {
		v = next(reply(1, m), v)
	}
	u.view.Set(v)
	tt.Frame()
	if !tt.HasText(locales.UsageOfCores(8)) || !tt.HasText("41%") {
		t.Fatal("the panel does not show the machine")
	}
	if err := tt.Click(locales.UsageHide()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if u.Shown.Peek() || tt.HasText(locales.UsageMachine()) {
		t.Fatal("the panel did not hide")
	}
	if dir := os.Getenv("GUIOS2_FRAMES"); dir != "" {
		u.Shown.Set(true)
		tt.SetScale(2)
		for _, look := range []string{"dark", "light"} {
			tt.SetDark(look == "dark")

			tt.Frame()
			f, err := os.Create(filepath.Join(dir, "usage-"+look+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
}
