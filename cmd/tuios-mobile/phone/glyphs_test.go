//go:build mygo0

package phone

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const blockArt = "\x1b[H\x1b[2J" +
	"\x1b[38;2;255;0;0m" + "\x1b[2;3H████████\x1b[3;3H████████\x1b[4;3H████████\x1b[5;3H████████" +
	"\x1b[0m\x1b[48;2;0;0;255m" + "\x1b[2;14H        \x1b[3;14H        \x1b[4;14H        \x1b[5;14H        " +
	"\x1b[0m\x1b[38;2;0;255;0m" + "\x1b[7;3H┌──────┐\x1b[8;3H│      │\x1b[9;3H│      │\x1b[10;3H└──────┘" +
	"\x1b[0m\x1b[38;2;255;255;0m" + "\x1b[7;14H▄▄▄▄▄▄▄▄\x1b[8;14H▀▀▀▀▀▀▀▀" +
	"\x1b[0m\x1b[38;2;255;0;255m" + "\x1b[9;14H▐██████▌\x1b[10;14H▐██████▌" +
	"\x1b[0m"

type artBackend struct{ t *termview.Term }

func (b *artBackend) Snapshot() Snapshot                                      { return Snapshot{} }
func (b *artBackend) Decide(string, dc.AttentionItem, dc.ApprovalReply) error { return nil }
func (b *artBackend) AnswerAsk(string, dc.AttentionItem, string) error        { return nil }
func (b *artBackend) Approval(string, string) (dc.Approval, error)            { return dc.Approval{}, nil }
func (b *artBackend) Prompt(string, string, string) (dc.Prompt, error)        { return dc.Prompt{}, nil }
func (b *artBackend) Answer(string, string, string, dc.PromptAnswer) (dc.PromptResult, error) {
	return dc.PromptResult{}, nil
}
func (b *artBackend) Mail(string, string, string, string) error      { return nil }
func (b *artBackend) Thread(string, string) ([]dc.Message, error)    { return nil, nil }
func (b *artBackend) Call(string, string, map[string]any, any) error { return nil }
func (b *artBackend) Windows(string, string) ([]dc.WindowRow, error) { return nil, nil }
func (b *artBackend) Layout(string, string) (*Tree, error)           { return nil, errors.New("none") }
func (b *artBackend) SetLayout(string, string, *Tree) error          { return nil }
func (b *artBackend) OpenPane(string, string, string, func()) Pane   { return artPane{b.t} }
func (b *artBackend) Pair(context.Context, string, string, func(PairStep)) (Paired, error) {
	return Paired{}, nil
}
func (b *artBackend) DeviceName() string                                  { return "" }
func (b *artBackend) Retry(string)                                        {}
func (b *artBackend) Add(context.Context, string, string) (string, error) { return "", nil }
func (b *artBackend) Forget(string) error                                 { return nil }
func (b *artBackend) AskRights(string) Rights                             { return Rights{} }
func (b *artBackend) Mark(string, map[string]any) (string, error)         { return "", nil }
func (b *artBackend) Dismiss(string, string) error                        { return nil }
func (b *artBackend) Refresh()                                            {}
func (b *artBackend) PublicKey() string                                   { return "" }
func (b *artBackend) TranscriptImage(string, string, string, string) ([]byte, error) {
	return nil, nil
}

func (b *artBackend) Transcript(string, string, string, string, string) (appui.Page, error) {
	return appui.Page{}, nil
}
func (b *artBackend) Do(string, string, map[string]any) (map[string]any, error) {
	return nil, nil
}
func (b *artBackend) Queue(string, dc.QueuedPrompt) (string, error)   { return "", nil }
func (b *artBackend) Queued(string, string, string) ([]Queued, error) { return nil, nil }
func (b *artBackend) Unqueue(string, string, string, string) error    { return nil }
func (b *artBackend) SendNow(string, string, string, string) error    { return nil }

type artPane struct{ t *termview.Term }

func (p artPane) Term() *termview.Term { return p.t }
func (p artPane) Send([]byte)          {}
func (p artPane) Err() string          { return "" }
func (p artPane) Refusal() error       { return nil }
func (p artPane) Fit(int, int)         {}
func (p artPane) Used()                {}
func (p artPane) Unsent() (int, int)   { return 0, 0 }
func (p artPane) SendUnsent()          {}
func (p artPane) DropUnsent()          {}
func (p artPane) Closed() bool         { return false }
func (p artPane) Close()               {}

// TestBlockArtHasNoSeams draws block art at three text sizes and at the
// densities of common phones: full blocks, cells with a background colour,
// upper and lower halves that meet, left and right halves around full
// blocks, and a box of light lines. It checks each filled shape pixel by
// pixel, one pixel in from its outer edges: no row or column of the ground
// may show inside it, and each side of the box is one unbroken line. Set
// TUIOS_QA_FRAMES to a folder to keep the frames.
func TestBlockArtHasNoSeams(t *testing.T) {
	for _, scale := range []float32{1, 2, 2.4375, 2.625, 3} {
		for _, font := range []float32{0.8, 1, 1.4} {
			t.Run(fmt.Sprintf("scale%.4g-font%.2g", scale, font), func(t *testing.T) {
				term := termview.New(24, 12, termview.Palette{}, nil)
				_, _ = term.Write([]byte(blockArt))
				a := New(&artBackend{t: term}, Hooks{}, Settings{})
				a.SystemDark = true
				a.fontScale = font
				a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, false)
				tt := ui.NewTesterWith(a.View, 420, 520, ui.TesterOptions{Dark: true})
				tt.SetScale(scale)
				for range 4 {
					tt.Frame()
				}
				img := tt.Image()
				if dir := os.Getenv("TUIOS_QA_FRAMES"); dir != "" {
					keep(t, img, filepath.Join(dir, fmt.Sprintf("blockart-scale%.4g-font%.2g.png", scale, font)))
				}
				checkSolid(t, img, "full blocks", rgb{255, 0, 0})
				checkSolid(t, img, "background cells", rgb{0, 0, 255})
				checkSolid(t, img, "upper and lower halves", rgb{255, 255, 0})
				checkSolid(t, img, "left and right halves", rgb{255, 0, 255})
				checkLines(t, img, "box lines", rgb{0, 255, 0})
			})
		}
	}
}

type rgb struct{ r, g, b uint8 }

func near(img *image.RGBA, x, y int, c rgb) bool {
	p := img.RGBAAt(x, y)
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return d(p.R, c.r)+d(p.G, c.g)+d(p.B, c.b) < 48
}

func bounds(img *image.RGBA, c rgb) image.Rectangle {
	var r image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if near(img, x, y, c) {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

func checkSolid(t *testing.T, img *image.RGBA, what string, c rgb) {
	t.Helper()
	r := bounds(img, c).Inset(1)
	if r.Dx() < 6 || r.Dy() < 6 {
		t.Fatalf("%s: no shape of the colour found (%v)", what, r)
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := true
		for x := r.Min.X; x < r.Max.X; x++ {
			if !near(img, x, y, c) {
				row = false
				t.Errorf("%s: pixel %d,%d is %v, not the colour of the shape: a seam between cells", what, x, y, img.RGBAAt(x, y))
				break
			}
		}
		if !row {
			return
		}
	}
}

func checkLines(t *testing.T, img *image.RGBA, what string, c rgb) {
	t.Helper()
	r := bounds(img, c)
	if r.Dx() < 20 || r.Dy() < 20 {
		t.Fatalf("%s: no box found (%v)", what, r)
	}
	fullRow := func(y int) bool {
		for x := r.Min.X + 1; x < r.Max.X-1; x++ {
			if !near(img, x, y, c) {
				return false
			}
		}
		return true
	}
	fullCol := func(x int) bool {
		for y := r.Min.Y + 1; y < r.Max.Y-1; y++ {
			if !near(img, x, y, c) {
				return false
			}
		}
		return true
	}
	half := r.Min.Y + r.Dy()/2
	top, bottom := false, false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		if fullRow(y) {
			if y < half {
				top = true
			} else {
				bottom = true
			}
		}
	}
	mid := r.Min.X + r.Dx()/2
	left, right := false, false
	for x := r.Min.X; x < r.Max.X; x++ {
		if fullCol(x) {
			if x < mid {
				left = true
			} else {
				right = true
			}
		}
	}
	if !top || !bottom || !left || !right {
		t.Errorf("%s: a side has a break (top %v, bottom %v, left %v, right %v)", what, top, bottom, left, right)
	}
}

func keep(t *testing.T, img image.Image, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestPaneSymbols(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	const icons = "│\ue0b0│\uf07b│\uf120│\U000f0219│"
	for _, percent := range []int{80, 100, 140} {
		t.Run(fmt.Sprint(percent), func(t *testing.T) {
			term := termview.New(24, 8, termview.Palette{}, nil)
			_, _ = term.Write([]byte("\x1b[?25l\x1b[38;2;0;255;255m\x1b[2;3H" + icons + "\x1b[1;38;2;255;255;0m\x1b[4;3H" + icons))
			a := New(&artBackend{t: term}, Hooks{}, Settings{})
			a.SystemDark = true
			a.fontScale = float32(percent) / 100
			a.Open(Route{Kind: routePane, Machine: "local", Session: "shell", Window: "one", Title: "\uf07b  Projects  \uf120  \U000f0219"}, false)
			tt := ui.NewTesterWith(func(c *ui.Context) {
				a.View(c)
				if term.HasSelection() {
					a.Hooks.Copy = c.WriteClipboard
					a.copySelection(artPane{term})
				}
			}, 393, 280, ui.TesterOptions{Dark: true})
			tt.SetScale(2)
			frames(tt)
			img := tt.Image()
			if dir := os.Getenv("TUIOS_QA_FRAMES"); dir != "" {
				keep(t, img, filepath.Join(dir, fmt.Sprintf("symbols-%d.png", percent)))
			}
			for _, color := range []rgb{{0, 255, 255}, {255, 255, 0}} {
				r := bounds(img, color)
				if r.Empty() {
					t.Fatal("missing bars")
				}
				for i := 1; i < 9; i += 2 {
					ink := 0
					for x := r.Min.X + (2*i-1)*r.Dx()/16 + 1; x < r.Min.X+(2*i+1)*r.Dx()/16-1; x++ {
						for y := r.Min.Y; y < r.Max.Y; y++ {
							if near(img, x, y, color) {
								ink++
							}
						}
					}
					if ink < 4 {
						t.Errorf("missing %U in row %v", []rune(icons)[i], r)
					}
				}
			}
			term.Select(term.PointAt(2, 1))
			term.Extend(term.PointAt(10, 1))
			tt.Frame()
			if tt.Clipboard() != icons {
				t.Fatalf("copied %q", tt.Clipboard())
			}
		})
	}
}
