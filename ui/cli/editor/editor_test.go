package editor

import (
	"bytes"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
	"tuios.dev/ui/uitest"
)

func host(t testing.TB, o Options, w, h int) (*Editor, *uitest.Host) {
	t.Helper()
	if o.Theme == "" {
		o.Theme = ThemeNight
	}
	e, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#17162a"), Accent: token.Hex("#7aa2f7")}).Fit(token.TrueColor)
	return e, uitest.New(e, w, h, th)
}

func mouse(h *uitest.Host, a ui.MouseAction, x, y int) {
	h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Action: a, Button: ui.Left, Count: 1}})
}

func double2(h *uitest.Host, x, y int) {
	mouse(h, ui.Press, x, y)
	mouse(h, ui.Release, x, y)
	h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Action: ui.Press, Button: ui.Left, Count: 2}})
	mouse(h, ui.Release, x, y)
}

func idea2(t testing.TB, name string) []byte {
	t.Helper()
	b, err := ideaFiles.ReadFile("ideas/" + name + ".tml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func at(t testing.TB, h *uitest.Host, s string) (int, int) {
	t.Helper()
	x, y, ok := h.Find(s)
	if !ok {
		t.Fatalf("%q is not on the screen:\n%s", s, h.Text())
	}
	return x, y
}

func valid(t testing.TB, src []byte) {
	t.Helper()
	l := tml.PersonLimits()
	if _, _, err := tml.Check(src, &tml.ValidateOptions{Limits: &l}); err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
}

func TestIdeasOpenAtEverySize(t *testing.T) {
	for i, it := range ideas {
		for _, size := range [][2]int{{80, 24}, {104, 32}, {150, 47}, {220, 60}} {
			e, h := host(t, Options{}, size[0], size[1])
			e.start(i)
			h.Draw()
			if e.mode != building || e.bad {
				t.Fatalf("%s: %s", it.name, e.note)
			}
			valid(t, e.Source())
			if x, n := h.Frame.Spills(); n > 0 {
				t.Errorf("%s at %v: %d cells spill, first %v", it.name, size, n, x)
			}
		}
	}
}

func TestDragFromListDropUndo(t *testing.T) {
	var saved []byte
	e, h := host(t, Options{Save: func(_ string, src []byte) error { saved = bytes.Clone(src); return nil }}, 150, 47)
	h.Press("enter")
	before := e.Source()
	x, y := at(t, h, "Table")
	parts := len(e.sc.units)
	mouse(h, ui.Press, x, y)
	for i := range 30 {
		mouse(h, ui.Motion, x+i*3, y+i/2)
		if len(e.sc.units) != parts || !bytes.Equal(e.Source(), before) {
			t.Fatal("the app changed during the drag")
		}
	}
	mouse(h, ui.Motion, 100, 38)
	if !strings.Contains(h.Text(), "Let go to put it here") {
		t.Fatalf("no place for it:\n%s", h.Text())
	}
	mouse(h, ui.Release, 100, 38)
	n := e.doc.Root().At(e.sel)
	if n == nil || n.AttrString("title") != "Table" {
		t.Fatalf("the new part is not chosen: %q", e.sel)
	}
	if !bytes.Equal(saved, e.Source()) {
		t.Error("the change is not saved")
	}
	h.Press("ctrl+z")
	if !bytes.Equal(e.Source(), before) || !bytes.Equal(saved, before) {
		t.Error("undo does not give the old text back")
	}
}

func TestMovePartBesideAnother(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "day")}, 150, 47)
	before := e.Source()
	x, y := at(t, h, "To do")
	tx, ty := at(t, h, "Sleep this week")
	mouse(h, ui.Press, x, y)
	mouse(h, ui.Motion, tx+30, ty+4)
	mouse(h, ui.Motion, tx+40, ty+4)
	mouse(h, ui.Release, tx+40, ty+4)
	nx, _ := at(t, h, "To do")
	sx, _ := at(t, h, "Sleep this week")
	if nx < sx {
		t.Errorf("To do is at %d, left of Sleep at %d", nx, sx)
	}
	h.Press("ctrl+z")
	if !bytes.Equal(e.Source(), before) {
		t.Error("undo does not give the old text back")
	}
}

func TestCardNeverLandsInsideACard(t *testing.T) {
	for _, idea := range []string{"shop", "day", "computer", "quiz", "garden"} {
		e, h := host(t, Options{Source: idea2(t, idea)}, 150, 44)
		before := e.Source()
		x, y := at(t, h, "Bars")
		for ty := e.canvas.Y; ty < e.canvas.Y+e.canvas.H; ty++ {
			for tx := e.canvas.X; tx < e.canvas.X+e.canvas.W; tx += 7 {
				mouse(h, ui.Press, x, y)
				mouse(h, ui.Motion, x+5, y)
				mouse(h, ui.Release, tx, ty)
				e.doc.Root().Walk(func(n *tml.Node, ptr string) bool {
					if up, _ := parentOf(ptr); n.Type == "card" && strings.Contains(ptr, "/") {
						for ; up != ""; up, _ = parentOf(up) {
							if e.doc.Root().At(up).Type == "card" {
								t.Fatalf("%s: dropped at %d,%d the bars are inside %s", idea, tx, ty, up)
							}
						}
					}
					return true
				})
				if !bytes.Equal(e.Source(), before) {
					h.Press("ctrl+z")
				}
			}
		}
		if !bytes.Equal(e.Source(), before) {
			t.Fatal("undo does not give the old text back")
		}
	}
}

func TestKeysDoWhatTheMouseDoes(t *testing.T) {
	e, h := host(t, Options{}, 80, 24)
	h.Press("enter")
	before := e.Source()
	h.Press("tab", "down", "enter")
	if e.drag == nil {
		t.Fatal("enter did not pick up the part")
	}
	h.Press("down", "enter")
	if e.sel == "" || bytes.Equal(e.Source(), before) {
		t.Fatal("enter did not put the part down")
	}
	h.Press("space", "up", "enter", "ctrl+d", "delete", "o", "esc", "ctrl+z", "ctrl+z", "ctrl+z", "ctrl+z", "ctrl+z")
	if !bytes.Equal(e.Source(), before) {
		t.Error("undo does not give the old text back")
	}
}

func TestDemoFileIsSavedClean(t *testing.T) {
	src, err := os.ReadFile("testdata/demo.tml")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := tml.Check(src, nil); err == nil {
		t.Fatal("the file of the demo is valid, so this tests nothing")
	}
	e, h := host(t, Options{Source: src}, 150, 47)
	saved := e.Source()
	valid(t, saved)
	if e.doc.CanUndo() {
		t.Error("opening the file is a change")
	}
	if s := string(saved); !strings.Contains(s, "<!-- a note of mine -->") || strings.Contains(s, "info-tint") || !strings.Contains(s, loom.AppID) {
		t.Errorf("not clean:\n%s", s)
	}
	at(t, h, "Cups by hour")
	for _, s := range []string{`<tml version="1"><text>border="true"</text></tml>`, `<tml version="1"><card border=`, "", "{"} {
		if got := tidy([]byte(s)); string(got) != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestMarkOnlyWhatTheEditorChanged(t *testing.T) {
	src := []byte(`<tml version="1"><col><text>One</text><text>Two</text></col></tml>`)
	saves := 0
	e, h := host(t, Options{Source: src, Save: func(string, []byte) error { saves++; return nil }}, 100, 30)
	if saves != 0 || !bytes.Equal(e.Source(), src) {
		t.Fatal("opening a file changed it")
	}
	x, y := at(t, h, "Two")
	h.Click(x, y)
	h.Press("ctrl+d")
	if e.doc.Root().AttrString("id") != loom.AppID {
		t.Errorf("no mark:\n%s", e.Source())
	}
	h.Press("ctrl+z")
	if !bytes.Equal(e.Source(), src) {
		t.Errorf("one undo does not give the old text back:\n%s", e.Source())
	}
}

func TestTypeInPlace(t *testing.T) {
	for _, c := range []struct{ idea, at, was, want, src string }{
		{"shop", "Good morning, Mia", "Good morning, Mia", "Hi {you} & <me>", ">Hi {{you}} &amp; &lt;me"},
		{"shop", "Cups by hour", "Cups by hour", "Today", `title="Today"`},
		{"shop", "Latte", "Latte", "Flat white", `"drink":"Flat white"`},
		{"shop", "46", "46", "50", `"cups":50`},
		{"shop", "10 am", "10 am", "Ten", `"time":"Ten"`},
		{"shop", "Cups today", "128", "256", `value="256"`},
		{"day", "degrees", "degrees", "in the shade", `label="in the shade"`},
		{"day", "Buy milk", "Buy milk", "Buy tea", `label="Buy tea"`},
		{"quiz", "Saturn", "Saturn", "Pluto", ">Pluto</button>"},
		{"quiz", "PLAYERS", "Players", "People", `title="People"`},
		{"quiz", "Frogs", "Frogs", "Toads", `"team":"Toads"`},
		{"garden", "Water the lily", "Water the lily", "Rest", `"Rest"`},
	} {
		t.Run(c.at, func(t *testing.T) {
			var saved []byte
			e, h := host(t, Options{Source: idea2(t, c.idea), Save: func(_ string, b []byte) error { saved = bytes.Clone(b); return nil }}, 150, 47)
			before := e.Source()
			x, y := at(t, h, c.at)
			if c.was == "128" {
				y += 3
			}
			double2(h, x, y)
			if e.typing == nil || e.typing.was != c.was {
				t.Fatalf("not typing %q: %+v", c.was, e.typing)
			}
			if s, ok := e.spotNow(); !ok || len(s.at) != len(c.was)+1 {
				t.Fatalf("the cursor has no place: %+v", s)
			}
			h.Press("ctrl+a")
			for i, r := range c.want {
				h.Type(string(r))
				if s, ok := e.spotNow(); !ok || s.text != c.want[:i+1] {
					t.Fatalf("the page shows %q, want %q", s.text, c.want[:i+1])
				}
				valid(t, e.Source())
			}
			if saved != nil {
				t.Error("saved before enter")
			}
			typing := e.Source()
			h.Press("esc")
			if e.typing != nil || !bytes.Equal(e.Source(), before) || e.doc.CanUndo() {
				t.Fatal("esc does not put the old text back")
			}
			double2(h, x, y)
			h.Press("ctrl+a")
			h.Type(c.want)
			h.Press("enter")
			if e.typing != nil || !bytes.Equal(e.Source(), typing) || !bytes.Equal(saved, typing) || !strings.Contains(string(typing), c.src) {
				t.Fatalf("enter does not keep %s:\n%s", c.src, e.Source())
			}
			h.Press("ctrl+z")
			if !bytes.Equal(e.Source(), before) {
				t.Error("one undo does not give the old text back")
			}
		})
	}
}

func TestTypeWithKeys(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "shop")}, 150, 47)
	x, y := at(t, h, "Cups today")
	h.Click(x+15, y)
	h.Press("enter")
	h.Press("9", "x", "tab")
	if !strings.Contains(string(e.Source()), `value="9x"`) {
		t.Errorf("the first key does not replace the number:\n%s", e.Source())
	}
	if e.typing == nil || e.typing.was != "Cups today" {
		t.Fatalf("tab does not go to the title: %+v", e.typing)
	}
	h.Press("end", "!", "enter")
	at(t, h, "Cups today!")
	h.Press("ctrl+z")
	if s := string(e.Source()); strings.Contains(s, "Cups today!") || !strings.Contains(s, "9x") {
		t.Errorf("the title is not one step:\n%s", s)
	}
	x, y = at(t, h, "Latte")
	double2(h, x, y)
	h.Press("tab", "ctrl+a", "a", "enter")
	at(t, h, "Type a number here")
	if e.typing == nil || e.typing.f.String() != "a" {
		t.Error("the wrong number is gone, or it was kept")
	}
	h.Press("esc")
	x, y = at(t, h, "Good morning")
	double2(h, x, y)
	h.Press("ctrl+a", "backspace")
	valid(t, e.Source())
	h.Click(x, y+6)
	at(t, h, "Good morning, Mia")
}

func TestFirstClickChoosesSecondClickTypes(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "shop")}, 150, 44)
	src := e.Source()
	x, y := at(t, h, "Good morning")
	h.Click(x+5, y)
	h.Press("x", "c", "u")
	if e.typing != nil || e.sel == "" || !bytes.Equal(e.Source(), src) {
		t.Fatal("the first click types, or a stray key changed the app")
	}
	at(t, h, "Change words")
	mouse(h, ui.Press, x+5, y)
	mouse(h, ui.Release, x+5, y)
	if e.typing == nil {
		t.Fatal("the second click does not type")
	}
	if e.typing.f.at != 5 {
		t.Fatalf("the second click does not put the cursor there: %+v", e.typing.f)
	}
	h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x + 6, Y: y, Action: ui.Press, Button: ui.Left, Count: 2}})
	h.Type("evening")
	h.Press("enter")
	at(t, h, "Good evening, Mia")
	h.Click(x+60, y)
	if e.sel != "" {
		t.Errorf("a click beside the words chose %q", e.sel)
	}
	x, y = at(t, h, "Undo")
	h.Click(x, y)
	at(t, h, "Good morning, Mia")
	x, _ = at(t, h, "Redo")
	h.Click(x, y)
	at(t, h, "Good evening, Mia")
}

func TestSamplesUntilSheChangesThem(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "shop")}, 150, 44)
	at(t, h, sampleMeans)
	x, y := at(t, h, "10 am")
	h.Click(x, y)
	h.Click(x, y)
	h.Type("!")
	h.Press("enter")
	at(t, h, "7 of 8 are samples")
	h.Press("ctrl+z")
	if strings.Contains(h.Text(), "7 of 8") {
		t.Error("undo does not make it a sample again")
	}
	x, y = at(t, h, "Cups today")
	h.Click(x+15, y)
	h.Press("ctrl+d")
	if n := strings.Count(string(e.Source()), `id="`+sampleID); n != 4 {
		t.Errorf("%d samples after a copy of one of three", n)
	}
	valid(t, e.Source())
	h.Click(x+2, y+4)
	h.Click(x+2, y+4)
	h.Type("7")
	h.Press("enter")
	if n := strings.Count(string(e.Source()), `id="`+sampleID); n != 3 {
		t.Errorf("%d samples after a change of one of four", n)
	}
}

func TestBarAndPlaceForParts(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "shop")}, 150, 44)
	x, y := at(t, h, "Click here or drag")
	h.Click(x, y)
	h.Press("down", "enter")
	if n := e.doc.Root().At(e.sel); n == nil || n.AttrString("title") != "Number" {
		t.Fatalf("no new number: %q", e.sel)
	}
	x, y = at(t, h, "Money in")
	h.Click(x, y)
	was, _ := e.sc.unit(e.sel)
	x, y = at(t, h, "Size")
	h.Click(x, y)
	h.Press("down", "enter", "enter")
	now, _ := e.sc.unit(e.sel)
	if now.r.Dx() < was.r.Dx()+6 || e.menu == nil {
		t.Errorf("wider twice: %v to %v", was.r, now.r)
	}
	valid(t, e.Source())
	for _, size := range [][2]int{{60, 20}, {80, 24}, {104, 32}} {
		e, h := host(t, Options{Source: idea2(t, "shop")}, size[0], size[1])
		for _, u := range e.sc.units {
			e.sel = u.ptr
			h.Draw()
			if x, n := h.Frame.Spills(); n > 0 {
				t.Errorf("%v %s: %d cells spill, first %v", size, u.ptr, n, x)
			}
			for _, b := range e.targets[e.barFrom:] {
				if b.r.X+b.r.W > e.geo.pane.X+e.geo.pane.W {
					t.Errorf("%v %s: %s is outside", size, u.ptr, b.id)
				}
			}
		}
	}
}

func TestLongWordsKeepACursor(t *testing.T) {
	for _, idea := range []string{"shop", "day", "computer", "quiz", "garden"} {
		for _, size := range [][2]int{{80, 24}, {150, 47}} {
			e, h := host(t, Options{Source: idea2(t, idea)}, size[0], size[1])
			units := len(e.sc.units)
			for i := range units {
				all, _ := e.spots(e.sc.units[i].ptr)
				for k := range all {
					if len(all[k].at) == 0 {
						continue
					}
					e.startTyping(e.sc.units[i].ptr, &all[k])
					h.Send(ui.Event{Kind: ui.PasteEvent, Text: "a very long line of words that does not fit in the place it has on the page"})
					h.Type("!")
					if x, n := h.Frame.Spills(); n > 0 {
						t.Errorf("%s %v %s: %d cells spill, first %v", idea, size, all[k].id, n, x)
					}
					h.Press("home", "delete", "end", "backspace", "esc")
				}
			}
			if e.doc.CanUndo() {
				t.Error("esc left a change")
			}
		}
	}
}

func TestTryItShowsTheCommand(t *testing.T) {
	cmd := "tuios tml run ~/shop/my-coffee-shop.tml"
	for _, size := range [][2]int{{60, 20}, {80, 24}, {150, 47}} {
		_, h := host(t, Options{Source: idea2(t, "shop"), Command: func() string { return cmd }}, size[0], size[1])
		h.Press("f5")
		at(t, h, cmd)
		if x, n := h.Frame.Spills(); n > 0 {
			t.Errorf("%d cells spill, first %v", n, x)
		}
	}
}

func TestAnyInputKeepsTheFileValid(t *testing.T) {
	keys := []string{"enter", "tab", "up", "down", "left", "right", "space", "esc", "a", "x", "shift+home", "ctrl+d", "ctrl+z", "ctrl+y", "delete", "f5", "shift+right", "shift+down", "shift+left", "shift+up", "7", "{", "<"}
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 1))
		names := []string{"shop", "day", "computer", "quiz", "garden", "empty"}
		src := idea2(t, names[seed%6])
		w, hh := 60+r.IntN(110), 20+r.IntN(35)
		e, h := host(t, Options{Source: src}, w, hh)
		for range 250 {
			x, y := r.IntN(w), r.IntN(hh)
			switch r.IntN(8) {
			case 0:
				double2(h, x, y)
			case 1, 2:
				mouse(h, ui.Press, x, y)
				for range 3 {
					mouse(h, ui.Motion, r.IntN(w), r.IntN(hh))
				}
				mouse(h, ui.Release, r.IntN(w), r.IntN(hh))
			case 3:
				h.RightClick(x, y)
			case 4:
				h.Wheel(x, y, 1-2*r.IntN(2))
			default:
				h.Press(keys[r.IntN(len(keys))])
			}
			valid(t, e.Source())
		}
		e.sizing = nil
		if e.typing != nil {
			e.endTyping(false)
		}
		for e.doc.Undo() {
		}
		if !bytes.Equal(e.Source(), src) {
			t.Fatalf("seed %d: undo does not give the old text back", seed)
		}
	}
}

func BenchmarkDragMove(b *testing.B) {
	e, h := host(b, Options{Source: idea2(b, "shop")}, 150, 44)
	x, y := at(b, h, "Cups by hour")
	mouse(h, ui.Press, x, y)
	mouse(h, ui.Motion, x+5, y+2)
	if e.drag == nil {
		b.Fatal("no drag")
	}
	i := 0
	for b.Loop() {
		i++
		mouse(h, ui.Motion, 45+i%100, 5+(i/7)%34)
	}
}

func TestSelectAccentedWord(t *testing.T) {
	src := bytes.Replace(idea2(t, "shop"), []byte("Good morning"), []byte("Cafe\u0301 morning"), 1)
	e, h := host(t, Options{Source: src}, 150, 44)
	x, y := at(t, h, "Caf")
	double2(h, x, y)
	h.Type("A")
	h.Press("enter")
	if !bytes.Contains(e.Source(), []byte(">A morning, Mia<")) {
		t.Fatalf("The replacement kept part of the old word. Got %s", e.Source())
	}
	h.Press("ctrl+z")
	x, y = at(t, h, "Caf")
	double2(h, x, y)
	mouse(h, ui.Press, x, y)
	mouse(h, ui.Motion, x+3, y)
	mouse(h, ui.Release, x+3, y)
	if e.typing == nil || e.typing.f.at != 3 {
		t.Fatal("The selection must stop before the accented letter.")
	}
}
