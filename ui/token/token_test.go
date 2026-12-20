package token

import (
	"image/color"
	"math"
	"testing"
)

func TestParseHex(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want RGB
		ok   bool
	}{
		{"#1a1B26", RGB{0x1a, 0x1b, 0x26}, true},
		{"#fff", RGB{255, 255, 255}, true},
		{"1a1b26", RGB{}, false},
		{"#1a1b2", RGB{}, false},
		{"#1a1b2g", RGB{}, false},
		{"#", RGB{}, false},
		{"", RGB{}, false},
	} {
		got, ok := ParseHex(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseHex(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if s := Hex("#1A1B26").String(); s != "#1a1b26" {
		t.Errorf("String = %q", s)
	}
}

func TestColorKinds(t *testing.T) {
	if Default.Kind() != KindDefault || Default.String() != "default" {
		t.Errorf("Default = %v", Default)
	}
	if c := ANSI(9); c.Kind() != KindANSI || c.Index() != 9 {
		t.Errorf("ANSI(9) = %v", c)
	}
	if c := Indexed(3); c != ANSI(3) {
		t.Errorf("Indexed(3) = %v, want ansi:3", c)
	}
	if c := Indexed(200); c.Kind() != KindIndexed || c.String() != "256:200" {
		t.Errorf("Indexed(200) = %v", c)
	}
	v := RGB{1, 2, 3}
	if got, ok := Truecolor(v).RGB(); !ok || got != v {
		t.Errorf("Truecolor round trip = %v, %v", got, ok)
	}
	var _ color.Color = v
	if RGBOf(color.RGBA{1, 2, 3, 255}) != v {
		t.Error("RGBOf lost a channel")
	}
}

func TestLabRoundTrip(t *testing.T) {
	for _, c := range []RGB{{}, {255, 255, 255}, {255, 0, 0}, {26, 27, 38}, {136, 57, 239}} {
		if got := c.Lab().RGB(); got != c {
			t.Errorf("%v round trips to %v", c, got)
		}
	}
	if c := (Lab{0.7, 0.4, 0.4}).RGB(); !c.Lab().inGamut() {
		t.Errorf("out of gamut colour mapped to %v, still out", c)
	}
}

func TestDeriveNeedsAccent(t *testing.T) {
	if _, err := Derive(Seeds{Ground: Hex("#000")}); err != ErrNoAccent {
		t.Fatalf("err = %v, want ErrNoAccent", err)
	}
}

// The elevation rule: lighter while there is room, else darker. A black
// ground lifts to the floor before it steps. On a light ground the overlay
// level is the exception: it goes toward white, lighter than the canvas.
func TestRampDirection(t *testing.T) {
	cases := map[string]float64{"tokyonight": 1, "gruvbox": 1, "black": 1, "latte": -1, "solarized-light": -1}
	for _, th := range testThemes {
		want, ok := cases[th.name]
		if !ok {
			continue
		}
		tm := MustDerive(th.s)
		prev := tm.Ground(Canvas).Lab().L
		for _, g := range []Ground{Surface, Raised, Overlay} {
			l := tm.Ground(g).Lab().L
			if g == Overlay && want < 0 {
				if c := tm.Ground(Canvas).Lab().L; l <= c {
					t.Errorf("%s: overlay at L %.3f is not lighter than the canvas at %.3f", th.name, l, c)
				}
				continue
			}
			if (l-prev)*want <= 0 {
				t.Errorf("%s: ground %d at L %.3f does not step %+v from %.3f", th.name, g, l, want, prev)
			}
			prev = l
		}
	}
	if l := MustDerive(Seeds{Ground: Hex("#000"), Accent: Hex("#f80")}).Ground(Surface).Lab().L; l < liftFloor-0.01 {
		t.Errorf("black surface at L %.3f, want the lift floor", l)
	}
}

func best(g RGB) float64 { return max(Contrast(RGB{255, 255, 255}, g), Contrast(RGB{}, g)) }

func checkFloor(t *testing.T, what string, f *Fitted, fg Color, bg RGB, floor float64) {
	t.Helper()
	got := Contrast(f.Shown(fg), bg)
	if want := min(floor, best(bg)) - 0.02; got < want {
		t.Errorf("%s: %v on %v reads at %.2f, want %.2f", what, f.Shown(fg), bg, got, want)
	}
}

// Every ink tier and every family's text clears its floor on every ground in
// every state, measured on the colours the depth shows.
func TestFloors(t *testing.T) {
	for _, th := range testThemes {
		tm := MustDerive(th.s)
		for _, d := range []Depth{TrueColor, Color256} {
			f := tm.Fit(d)
			for g := range nGround {
				for s := range State(nState) {
					if s&Disabled != 0 {
						continue
					}
					bg := f.Shown(f.Fill(g, s).Bg)
					in := f.Ink(g, s)
					name := th.name + "/" + d.String()
					checkFloor(t, name+" fg", f, in.Fg.Color, bg, floorFg)
					checkFloor(t, name+" muted", f, in.Muted.Color, bg, floorMuted)
					checkFloor(t, name+" faint", f, in.Faint.Color, bg, floorFaint)
					for fm := range nFamily {
						checkFloor(t, name+" family text", f, f.Family(fm, g, s).Text.Color, bg, floorText)
					}
				}
				for fm := range nFamily {
					v := f.Family(fm, g, 0)
					checkFloor(t, th.name+" on solid", f, v.OnSolid, f.Shown(v.Solid), floorText)
				}
			}
		}
	}
}

// Neighbours on the ramp, and the rest, hover and selected look of a ground,
// never land on one colour, at any colour depth.
func TestNeighboursDistinct(t *testing.T) {
	for _, th := range testThemes {
		tm := MustDerive(th.s)
		for _, d := range []Depth{TrueColor, Color256} {
			f := tm.Fit(d)
			name := th.name + "/" + d.String()
			for _, p := range [][2]Ground{{Canvas, Surface}, {Surface, Raised}, {Raised, Overlay}} {
				if !f.Distinct(f.Fill(p[0], 0).Bg, f.Fill(p[1], 0).Bg) {
					t.Errorf("%s: grounds %d and %d look the same (%v)", name, p[0], p[1], f.Shown(f.Fill(p[0], 0).Bg))
				}
			}
			for g := range nGround {
				for _, p := range [][2]State{
					{0, Hover}, {0, Selected}, {Hover, Selected}, {0, Pressed}, {Hover, Pressed},
					{Selected, Selected | Hover}, {Selected, Selected | Focused},
				} {
					a, b := f.Fill(g, p[0]).Bg, f.Fill(g, p[1]).Bg
					if !f.Distinct(a, b) {
						t.Errorf("%s ground %d: states %b and %b look the same (%v)", name, g, p[0], p[1], f.Shown(a))
					}
				}
			}
		}
	}
}

// A selected row keeps the hue of the selected fill when it is also hovered,
// pressed or focused: it steps in lightness and chroma, never in hue. The
// hue difference is weighted by chroma, so rounding noise on a quiet tint
// does not count.
func TestSelectedHueFamily(t *testing.T) {
	for _, th := range testThemes {
		tm := MustDerive(th.s)
		for _, d := range []Depth{TrueColor, Color256} {
			f := tm.Fit(d)
			for g := range nGround {
				base := f.Shown(f.Fill(g, Selected).Bg).Lab()
				for _, s := range []State{Selected | Hover, Selected | Pressed, Selected | Focused, Selected | Focused | Hover} {
					v := f.Shown(f.Fill(g, s).Bg).Lab()
					dh := 2 * math.Sqrt(base.Chroma()*v.Chroma()) * math.Sin(hueGap(base, v)*math.Pi/360)
					if dh > 0.025 {
						t.Errorf("%s/%s ground %d: state %b at %v leaves the hue of selected %v", th.name, d, g, s, f.Shown(f.Fill(g, s).Bg), f.Shown(f.Fill(g, Selected).Bg))
					}
				}
			}
		}
	}
}

func TestStates(t *testing.T) {
	f := MustDerive(testThemes[0].s).Fit(TrueColor)
	for g := range nGround {
		if f.Fill(g, Disabled|Hover) != f.Fill(g, Disabled) {
			t.Errorf("ground %d: hover changes a disabled fill", g)
		}
		if f.Fill(g, Focused) != f.Fill(g, 0) {
			t.Errorf("ground %d: focus changes an unselected fill", g)
		}
		if !f.Fill(g, Selected|Focused).Bar || f.Fill(g, Selected).Bar {
			t.Errorf("ground %d: the accent bar is for selected and focused only", g)
		}
		if f.Ink(g, Disabled).Fg != f.Ink(g, 0).Faint {
			t.Errorf("ground %d: disabled text is not the faint tier", g)
		}
	}
}

func Test16(t *testing.T) {
	f := MustDerive(testThemes[0].s).Fit(Color16)
	for g := range nGround {
		for s := range State(nState) {
			if f.Fill(g, s).Bg != Default {
				t.Fatalf("ground %d state %b has a fill at 16 colours", g, s)
			}
		}
		if f.Fill(g, Hover).Attrs != Underline || f.Fill(g, Selected).Attrs != Reverse || f.Fill(g, Pressed).Attrs != Reverse {
			t.Errorf("ground %d: states are %v %v %v", g, f.Fill(g, Hover).Attrs, f.Fill(g, Selected).Attrs, f.Fill(g, Pressed).Attrs)
		}
	}
	if c := f.Family(Danger, Canvas, 0).Text; c != (Pen{Color: ANSI(9)}) {
		t.Errorf("danger = %+v, want bright red with no mark on a dark ground", c)
	}
	if c := f.Family(Info, Canvas, 0).Text.Color; c != ANSI(12) {
		t.Errorf("info = %v, want bright blue on a dark ground", c)
	}
	light := MustDerive(testThemes[1].s).Fit(Color16)
	if c := light.Family(Danger, Canvas, 0).Text.Color; c != ANSI(1) {
		t.Errorf("danger on a light ground = %v, want slot 1", c)
	}
	if p := light.Family(Warning, Canvas, 0).Text; p != (Pen{Attrs: Underline}) {
		t.Errorf("yellow warning on a light ground = %+v, want the default colour with an underline", p)
	}
	if c := f.Family(Accent, Canvas, 0).Text.Color; c != ANSI(12) && c != ANSI(4) {
		t.Errorf("a blue accent took %v", c)
	}
	if m := f.Ink(Canvas, 0).Muted; m != (Pen{Color: ANSI(8)}) {
		t.Errorf("muted = %+v", m)
	}

	ansi := make([]color.Color, 16)
	for i := range ansi {
		ansi[i] = xtermANSI[i]
	}
	ansi[3] = Hex("#d03020")
	f = MustDerive(Seeds{Ground: Hex("#000"), Accent: Hex("#5af"), ANSI: ansi}).Fit(Color16)
	if a := f.Family(Danger, Canvas, 0).Text.Attrs; a != Bold|Underline {
		t.Errorf("red warning: danger marks = %v, want bold and underline", a)
	}
	if a := f.Family(Warning, Canvas, 0).Text.Attrs; a != Underline {
		t.Errorf("red warning: warning marks = %v, want underline", a)
	}

	ansi[8] = Hex("#414868")
	f = MustDerive(Seeds{Ground: Hex("#1a1b26"), Accent: Hex("#7aa2f7"), ANSI: ansi}).Fit(Color16)
	if m := f.Ink(Canvas, 0).Muted; m != (Pen{Attrs: Faint}) {
		t.Errorf("dim grey 8: muted = %+v, want faint", m)
	}
	if b := f.Lines(Canvas).Border; b != ANSI(8) {
		t.Errorf("dim grey 8: border = %v, want grey 8, which still draws a quiet line", b)
	}
	ansi[8] = Hex("#1c1d28")
	f = MustDerive(Seeds{Ground: Hex("#1a1b26"), Accent: Hex("#7aa2f7"), ANSI: ansi}).Fit(Color16)
	if b := f.Lines(Canvas).Border; b != ANSI(7) {
		t.Errorf("grey 8 on the ground: border = %v, want grey 7", b)
	}
}

func TestNoColor(t *testing.T) {
	f := MustDerive(testThemes[1].s).Fit(NoColor)
	for g := range nGround {
		for s := range State(nState) {
			in := f.Ink(g, s)
			for fm := range nFamily {
				v := f.Family(fm, g, s)
				if v.Solid|v.OnSolid|v.Tint|v.Text.Color|in.Fg.Color|in.Muted.Color|in.Faint.Color|f.Fill(g, s).Bg != Default {
					t.Fatalf("ground %d state %b family %d writes a colour", g, s, fm)
				}
			}
		}
	}
	if a := f.Family(Danger, Canvas, 0).Text.Attrs; a != Bold|Underline {
		t.Errorf("danger marks = %v", a)
	}
	if a := f.Ink(Canvas, 0).Muted.Attrs; a != Faint {
		t.Errorf("muted = %v, want faint", a)
	}
}

func TestDefaultSeeds(t *testing.T) {
	tm := MustDerive(Seeds{Ground: Hex("#fdf6e3"), Accent: Hex("#268bd2")})
	if c := Contrast(tm.Ink(), tm.Ground(Canvas)); c < floorFg {
		t.Errorf("derived ink reads at %.2f", c)
	}
	ansi := make([]color.Color, 16)
	for i := range ansi {
		ansi[i] = RGB{uint8(i), 0, 0}
	}
	tm = MustDerive(Seeds{Accent: Hex("#268bd2"), ANSI: ansi})
	if tm.Family(Danger) != (RGB{1, 0, 0}) || tm.Family(Success) != (RGB{2, 0, 0}) {
		t.Errorf("status did not come from the ANSI palette: %v %v", tm.Family(Danger), tm.Family(Success))
	}
}

func TestLerp(t *testing.T) {
	a := MustDerive(testThemes[0].s).Fit(TrueColor)
	b := MustDerive(testThemes[1].s).Fit(TrueColor)
	if a.Lerp(b, 0) != a || a.Lerp(b, 1) != b {
		t.Fatal("Lerp at 0 or 1 is not an end")
	}
	m := a.Lerp(b, 0.5)
	x, y, z := a.Shown(a.Fill(Canvas, 0).Bg).Lab().L, m.Shown(m.Fill(Canvas, 0).Bg).Lab().L, b.Shown(b.Fill(Canvas, 0).Bg).Lab().L
	if !(x < y && y < z) {
		t.Errorf("half way canvas L %.3f is not between %.3f and %.3f", y, x, z)
	}
	c := MustDerive(testThemes[1].s).Fit(Color256)
	if a.Lerp(c, 0.4) != a || a.Lerp(c, 0.6) != c {
		t.Error("a 256 lerp does not switch at the half way point")
	}
}

func TestSeriesAndLines(t *testing.T) {
	for _, th := range testThemes {
		f := MustDerive(th.s).Fit(TrueColor)
		canvas := f.Shown(f.Fill(Canvas, 0).Bg)
		for i := range 6 {
			checkFloor(t, th.name+" series", f, f.Series(i), canvas, floorFaint)
		}
		l := f.Lines(Canvas)
		checkFloor(t, th.name+" border", f, l.Border, canvas, 1.4)
		checkFloor(t, th.name+" strong", f, l.Strong, canvas, 3)
		if f.Distinct(f.Shadow(), f.Fill(Canvas, 0).Bg) == (canvas.Lab().L < 0.02) {
			t.Errorf("%s: shadow %v on canvas %v", th.name, f.Shown(f.Shadow()), canvas)
		}
	}
}
