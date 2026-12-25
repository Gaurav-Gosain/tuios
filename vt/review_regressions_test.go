package vt_test

import (
	"fmt"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"
)

func TestPenAfterAltScreen(t *testing.T) {
	for _, m := range []string{"47", "1047"} {
		t.Run(m, func(t *testing.T) {
			fast := vt.NewEmulator(20, 5)
			ref := vt.NewReferenceEmulatorForTest(20, 5)
			chunks := []string{
				"\x1b[31mred",
				"\x1b[?" + m + "h\x1b[32mgreen\x1b[?" + m + "l",
				"still",
			}
			for _, s := range chunks {
				_, _ = fast.Write([]byte(s))
				_, _ = ref.Write([]byte(s))
			}
			for x := range 20 {
				fc := fast.CellAt(x, 0)
				rc := ref.CellAt(x, 0)
				if *fc != *rc {
					t.Fatalf("col %d: got %+v, want %+v", x, *fc, *rc)
				}
			}
		})
	}
}

func TestPenIntoAltScreen(t *testing.T) {
	for _, m := range []string{"47", "1047", "1049"} {
		t.Run(m, func(t *testing.T) {
			fast := vt.NewEmulator(20, 5)
			ref := vt.NewReferenceEmulatorForTest(20, 5)
			chunks := []string{
				"\x1b[?" + m + "h\x1b[32mgreen\x1b[?" + m + "l",
				"\x1b[31mred",
				"\x1b[?" + m + "hinside",
			}
			for _, s := range chunks {
				_, _ = fast.Write([]byte(s))
				_, _ = ref.Write([]byte(s))
			}
			for y := range 5 {
				for x := range 20 {
					fc := fast.CellAt(x, y)
					rc := ref.CellAt(x, y)
					if *fc != *rc {
						t.Fatalf("cell %d,%d: got %+v, want %+v", x, y, *fc, *rc)
					}
				}
			}
		})
	}
}

func TestStyleTablePackedInsideARun(t *testing.T) {
	for _, first := range []string{"", "\x1b[31mx"} {
		t.Run(fmt.Sprintf("%q", first), func(t *testing.T) {
			var all strings.Builder
			all.WriteString(first)
			for i := range 2060 {
				fmt.Fprintf(&all, "\x1b[38;2;%d;%d;1m\x1b[48;2;%d;%d;2m%s", i&255, i>>8, i&255, i>>8, strings.Repeat("世", 25))
			}
			data := []byte(all.String())
			fast := vt.NewEmulator(20, 4)
			fast.SetScrollbackMaxLines(5000)
			ref := vt.NewReferenceEmulatorForTest(20, 4)
			ref.SetScrollbackMaxLines(5000)
			_, _ = fast.Write(data)
			_, _ = ref.Write(data)
			for y := range 4 {
				for x := range 20 {
					fc := fast.CellAt(x, y)
					rc := ref.CellAt(x, y)
					if *fc != *rc {
						t.Fatalf("cell %d,%d: got %+v, want %+v", x, y, *fc, *rc)
					}
				}
			}
			if fast.ScrollbackLen() != ref.ScrollbackLen() {
				t.Fatalf("scrollback len = %d, want %d", fast.ScrollbackLen(), ref.ScrollbackLen())
			}
		})
	}
}

func TestManyStylesResize(t *testing.T) {
	for _, oneLine := range []bool{false, true} {
		for _, z := range [][2]int{{120, 40}, {200, 60}, {250, 80}, {320, 90}} {
			t.Run(fmt.Sprint(z, oneLine), func(t *testing.T) {
				w, h := z[0], z[1]
				var sb strings.Builder
				i := 0
				for range 6 * h {
					for range w {
						fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%d;48;2;%d;9;9m\u2580", i&255, i>>8&255, i>>16, i&255)
						i++
					}
					if !oneLine {
						sb.WriteString("\x1b[0m\r\n")
					}
				}
				e := vt.NewEmulator(w, h)
				e.SetScrollbackMaxLines(10000)
				_, _ = e.Write([]byte(sb.String()))
				e.Resize(w-10, h)
				e.Resize(w+30, h+10)

				e.ScrollbackRows(0, e.ScrollbackLen(), func(row int, line uv.Line) bool {
					for x := range line {
						c := &line[x]
						if c.Content == "\u2580" && (c.Style.Fg == nil || c.Style.Bg == nil) {
							t.Fatalf("scrollback row %d col %d lost style: %+v", row, x, *c)
						}
					}
					return true
				})
				for y := range e.Height() {
					for x := range e.Width() {
						c := e.CellAt(x, y)
						if c != nil && c.Content == "\u2580" && (c.Style.Fg == nil || c.Style.Bg == nil) {
							t.Fatalf("screen %d,%d lost style: %+v", x, y, *c)
						}
					}
				}
			})
		}
	}
}

func TestCustomCsiJHandlerPreservesFastPaths(t *testing.T) {
	keep := func(p ansi.Params) bool {
		n, _, _ := p.Param(0, 0)
		return n == 3 && len(p) == 1
	}
	fast := vt.NewEmulator(80, 24)
	fast.SetScrollbackMaxLines(1000)
	fast.RegisterCsiHandler('J', keep)

	ref := vt.NewReferenceEmulatorForTest(80, 24)
	ref.SetScrollbackMaxLines(1000)
	ref.RegisterCsiHandler('J', keep)

	var sb strings.Builder
	for i := range 200 {
		fmt.Fprintf(&sb, "\x1b[32mPASS\x1b[0m line %04d\r\n", i)
	}
	sb.WriteString("\x1b[3J\x1b[2J\x1b[1;1H\x1b[31mafter\x1b[0m\r\n")
	data := []byte(sb.String())

	_, _ = fast.Write(data)
	_, _ = ref.Write(data)

	if fast.ScrollbackLen() != ref.ScrollbackLen() || fast.ScrollbackLen() == 0 {
		t.Fatalf("scrollback len = %d, want %d (>0)", fast.ScrollbackLen(), ref.ScrollbackLen())
	}
	for y := range 24 {
		for x := range 80 {
			if *fast.CellAt(x, y) != *ref.CellAt(x, y) {
				t.Fatalf("cell %d,%d: got %+v, want %+v", x, y, *fast.CellAt(x, y), *ref.CellAt(x, y))
			}
		}
	}
}

func TestStreamSimpleLinesMixedNonASCII(t *testing.T) {
	var sb strings.Builder
	for i := range 400 {
		if i%50 == 49 {
			sb.WriteString("✓ done\r\n")
			continue
		}
		sb.WriteString("plain line of a log that a build writes, about eighty columns wide, all ascii\r\n")
	}
	data := []byte(sb.String())

	fast := vt.NewEmulator(207, 55)
	fast.SetScrollbackMaxLines(2000)
	ref := vt.NewReferenceEmulatorForTest(207, 55)
	ref.SetScrollbackMaxLines(2000)

	_, _ = fast.Write([]byte("\x1b[55;1H"))
	_, _ = ref.Write([]byte("\x1b[55;1H"))
	_, _ = fast.Write(data)
	_, _ = ref.Write(data)

	if fast.ScrollbackLen() != ref.ScrollbackLen() {
		t.Fatalf("scrollback len = %d, want %d", fast.ScrollbackLen(), ref.ScrollbackLen())
	}
	for y := range 55 {
		for x := range 207 {
			if *fast.CellAt(x, y) != *ref.CellAt(x, y) {
				t.Fatalf("cell %d,%d: got %+v, want %+v", x, y, *fast.CellAt(x, y), *ref.CellAt(x, y))
			}
		}
	}
}

func TestWrapCutBoxWithVS16(t *testing.T) {
	pre := "〽〽〽〽〽〽〽〽〽〽〽〽〽〽〽〽\x1b[G"
	cases := []struct {
		name   string
		chunks []string
		w, h   int
		rw, rh int
	}{
		{name: "one-write", chunks: []string{pre, "─\uFE0F"}, w: 21, h: 1, rw: 40, rh: 5},
		{name: "cut-after-box", chunks: []string{pre, "─", "\uFE0F"}, w: 21, h: 1, rw: 40, rh: 5},
		{name: "sun", chunks: []string{pre, "\u2600\uFE0F"}, w: 21, h: 1, rw: 40, rh: 5},
		{name: "no-autowrap-last-col-vs16", chunks: []string{"\x1b[?7l\x1b[1;21H─\uFE0F"}, w: 21, h: 2, rw: 40, rh: 5},
		{name: "no-autowrap-last-col-combining", chunks: []string{"\x1b[?7l\x1b[1;21H─\u0301"}, w: 21, h: 2, rw: 40, rh: 5},
		{name: "wide-plus-zwj", chunks: []string{"世\u200D界"}, w: 20, h: 2, rw: 40, rh: 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fast := vt.NewEmulator(tc.w, tc.h)
			fast.SetScrollbackMaxLines(40)
			ref := vt.NewReferenceEmulatorForTest(tc.w, tc.h)
			ref.SetScrollbackMaxLines(40)
			for _, s := range tc.chunks {
				_, _ = fast.Write([]byte(s))
				_, _ = ref.Write([]byte(s))
			}
			fast.Resize(tc.rw, tc.rh)
			ref.Resize(tc.rw, tc.rh)
			if fast.ScrollbackLen() != ref.ScrollbackLen() {
				t.Fatalf("scrollback len = %d, want %d", fast.ScrollbackLen(), ref.ScrollbackLen())
			}
			for y := range tc.rh {
				for x := range tc.rw {
					fc := fast.CellAt(x, y)
					rc := ref.CellAt(x, y)
					if *fc != *rc {
						t.Fatalf("cell %d,%d: got %+v, want %+v", x, y, *fc, *rc)
					}
				}
			}
		})
	}
}
