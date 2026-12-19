package termio

import (
	"bytes"
	"fmt"
	"math/rand"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/cell"
	"tuios.dev/vt"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) take() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := append([]byte(nil), l.b.Bytes()...)
	l.b.Reset()
	return out
}

// TestScreenDrawsStringFramesAsTheirCells is a wire compatibility check: a
// frame that reaches the Screen as a string (the screen saver, the fullscreen
// fast path, the crash screen) must leave the terminal showing the cells the
// string draws. The first string frame once crashed the client: the scratch
// buffer it is drawn into did not exist yet.
func TestScreenDrawsStringFramesAsTheirCells(t *testing.T) {
	const w, h = 60, 12
	for _, out := range []Output{{Raw: true}, {Raw: false}} {
		t.Run(fmt.Sprintf("raw=%v", out.Raw), func(t *testing.T) {
			term := &lockedBuffer{}
			s := New(term, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, out)
			screen := vt.NewEmulator(w, h)
			for i := range 5 {
				frame := fmt.Sprintf("\x1b[1;38;2;200;80;10mframe %d\x1b[m\nsecond \x1b[44mline\x1b[m %d\n\n漢字 wide %d", i, i*7, i)
				s.FrameString(frame, w, h)
				s.Flush(tea.View{AltScreen: true}, true)
				s.Commit()
				s.out.flush()
				written := term.take()
				if !out.Raw {
					written = bytes.ReplaceAll(written, []byte("\n"), []byte("\r\n"))
				}
				_, _ = screen.Write(written)

				want := uv.NewScreenBuffer(w, h)
				uv.NewStyledString(frame).Draw(want, want.Bounds())
				for y := range h {
					for x := range w {
						got, exp := screen.CellAt(x, y), want.CellAt(x, y)
						if exp == nil || exp.Content == "" {
							continue
						}
						if got == nil || got.Content != exp.Content || !got.Style.Equal(&exp.Style) {
							t.Fatalf("frame %d cell %d,%d: terminal has %+v, the string draws %+v", i, x, y, got, exp)
						}
					}
				}
			}
			s.Close()
		})
	}
}

// TestRowDiffWritesWhatTheFullDiffWrites is a wire check for the diff of
// changed rows only. The ways it could go wrong, each driven below: a changed
// row compared as the same and left stale; a scroll found from rows the
// frame did not mark; the frame shown not updated for a row that changed; a
// resize diffed by rows. Every frame goes to two screens: one told which rows
// changed, one told every row did. Both must write the same bytes, and the
// terminal each writes to must show the frame.
func TestRowDiffWritesWhatTheFullDiffWrites(t *testing.T) {
	env := []string{"TERM=xterm-256color"}
	words := []string{"alpha", "beta", "gamma", "delta", "$ ls -la", "", "", "total 48"}
	for seed := range int64(6) {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			w, h := 40, 12
			rowOut, fullOut := &lockedBuffer{}, &lockedBuffer{}
			rows := New(rowOut, env, colorprofile.TrueColor, Output{Raw: true})
			full := New(fullOut, env, colorprofile.TrueColor, Output{Raw: true})
			rowTerm, fullTerm := vt.NewEmulator(w, h), vt.NewEmulator(w, h)
			lines := make([]string, h)
			for i := range lines {
				lines[i] = words[rng.Intn(len(words))]
			}
			wide := seed%3 == 2
			sb := uv.NewScreenBuffer(w, h)
			tab := cell.NewTable()
			cb := cell.NewBuffer(w, h, tab)
			for frame := range 300 {
				prev := append([]string(nil), lines...)
				resized := false
				switch op := rng.Intn(10); {
				case op < 4:
					y := rng.Intn(h)
					lines[y] += string(rune('a' + rng.Intn(26)))
					if len(lines[y]) > w {
						lines[y] = lines[y][:2]
					}
				case op < 6:
					for range 1 + rng.Intn(3) {
						lines[rng.Intn(h)] = words[rng.Intn(len(words))]
					}
				case op < 8:
					k := 1 + rng.Intn(3)
					lines = append(lines[k:], make([]string, k)...)
					for i := h - k; i < h; i++ {
						lines[i] = words[rng.Intn(len(words))]
					}
				case op < 9:
				default:
					if frame%2 == 0 {
						w, h = 40, 12
					} else {
						w, h = 44, 10
					}
					rowTerm.Resize(w, h)
					fullTerm.Resize(w, h)
					for len(lines) < h {
						lines = append(lines, "")
					}
					lines = lines[:h]
					sb = uv.NewScreenBuffer(w, h)
					cb = cell.NewBuffer(w, h, tab)
					resized = true
				}
				mask := make([]bool, h)
				for y, l := range lines {
					if !resized && y < len(prev) && prev[y] == l {
						continue
					}
					mask[y] = true
					style := ""
					if y%3 == 0 {
						style = "\x1b[38;5;" + fmt.Sprint(16+y) + "m"
					}
					if wide && y == 4 {
						l = "漢字 " + l
					}
					sb.FillArea(nil, uv.Rect(0, y, w, 1))
					uv.NewStyledString(style+l).Draw(sb, uv.Rect(0, y, w, 1))
					cb.Fill(cell.Rect{X: 0, Y: y, W: w, H: 1}, cell.Blank)
					cb.Parse(0, y, style+l, 0)
				}
				rows.FrameRows(cb, mask)
				full.Frame(cb)
				for _, s := range []*Screen{rows, full} {
					s.Flush(tea.View{AltScreen: true}, true)
					s.Commit()
					s.out.flush()
				}
				gotRows, gotFull := rowOut.take(), fullOut.take()
				if !bytes.Equal(gotRows, gotFull) {
					t.Fatalf("frame %d: the row diff wrote %q, the full diff %q", frame, gotRows, gotFull)
				}
				_, _ = rowTerm.Write(gotRows)
				_, _ = fullTerm.Write(gotFull)
				for y := range h {
					for x := range w {
						a, want := rowTerm.CellAt(x, y), sb.CellAt(x, y)
						if want == nil || want.Content == "" {
							continue
						}
						if a == nil || a.Content != want.Content || !a.Style.Equal(&want.Style) {
							t.Fatalf("frame %d cell %d,%d: the terminal shows %+v, the frame has %+v", frame, x, y, a, want)
						}
					}
				}
			}
			rows.Close()
			full.Close()
		})
	}
}

// TestScreenStepsColoursDown checks that a frame reaches a 256-colour and a
// 16-colour terminal with its colours stepped down as the profile says.
func TestScreenStepsColoursDown(t *testing.T) {
	const w, h = 30, 4
	for _, p := range []colorprofile.Profile{colorprofile.ANSI256, colorprofile.ANSI, colorprofile.Ascii} {
		t.Run(p.String(), func(t *testing.T) {
			term := &lockedBuffer{}
			s := New(term, []string{"TERM=xterm-256color"}, p, Output{Raw: true})
			frame := "\x1b[1;38;2;200;80;10mhot\x1b[m \x1b[48;2;10;20;200mcold\x1b[m \x1b[38;5;201mpink\x1b[m"
			s.FrameString(frame, w, h)
			s.Flush(tea.View{AltScreen: true}, true)
			s.Commit()
			s.out.flush()
			screen := vt.NewEmulator(w, h)
			_, _ = screen.Write(term.take())
			want := uv.NewScreenBuffer(w, h)
			uv.NewStyledString(frame).Draw(want, want.Bounds())
			for x := range 15 {
				got, exp := screen.CellAt(x, 0), want.CellAt(x, 0)
				conv := uv.ConvertStyle(exp.Style, p)
				if got.Content != exp.Content || !got.Style.Equal(&conv) {
					t.Fatalf("cell %d: terminal has %q %+v, want %q %+v", x, got.Content, got.Style, exp.Content, conv)
				}
			}
			s.Close()
		})
	}
}
