package phone

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func segment(icon rune, text, color string) string {
	const box = "49;51;66"
	left, right := string(rune(0xe0b6)), string(rune(0xe0b4))
	return "\x1b[38;2;" + color + "m" + left + "\x1b[38;2;20;20;30;48;2;" + color + "m" + string(icon) + "\x1b[38;2;" + color + ";48;2;" + box + "m" + right + "\x1b[38;2;230;230;240m " + text +
		"\x1b[0m\x1b[38;2;" + box + "m" + right + "\x1b[0m"
}

func promptShot(t *testing.T, cols, rows int, text string) *image.RGBA {
	t.Helper()
	term := termview.New(cols, rows, TermPalette(true), nil)
	_, _ = term.Write([]byte("\x1b[H\x1b[2J\x1b[?25l" + text))
	_, tt := openWith(t, &artBackend{}, onePane("art"), artPane{term}, 700, 852, 2)
	return tt.Image()
}

// TestCapsJoinTheirBox: a round or a pointed end is as high as the line and
// touches the box that it ends, with no seam.
func TestCapsJoinTheirBox(t *testing.T) {
	green, red := rgb{0, 255, 0}, rgb{255, 0, 0}
	for _, c := range []struct {
		left, right rune
	}{{0xe0b6, 0xe0b4}, {0xe0b2, 0xe0b0}, {0xe0ba, 0xe0bc}, {0xe0be, 0xe0b8}, {0xe0c2, 0xe0c0}, {0xe0ca, 0xe0c8}, {0xe0d4, 0xe0d2}} {
		img := promptShot(t, 40, 24, "\x1b[38;2;0;255;0m"+string(c.left)+"\x1b[48;2;255;0;0m   \x1b[49m"+string(c.right))
		box, caps := bounds(img, red), bounds(img, green)
		cell := box.Dx() / 3
		if caps.Min.X >= box.Min.X || caps.Max.X <= box.Max.X || box.Min.X-caps.Min.X > cell+1 || caps.Max.X-box.Max.X > cell+1 {
			t.Errorf("%U and %U are at %v beside the box at %v", c.left, c.right, caps, box)
		}
		if caps.Min.Y > box.Min.Y+2 || caps.Max.Y < box.Max.Y-2 {
			t.Errorf("%U and %U are %v high, the box %v", c.left, c.right, caps, box)
		}
		for _, x := range []int{box.Min.X - 1, box.Max.X} {
			n := 0
			for y := box.Min.Y; y < box.Max.Y; y++ {
				if p := img.RGBAAt(x, y); p.G > 100 {
					n++
				}
			}
			if n < box.Dy()/3 {
				t.Errorf("%U and %U leave a seam at %d", c.left, c.right, x)
			}
		}
	}
}

// TestIconsTakeTheirRoom: an icon fills its cell, and grows into the blank cell
// beside it as in kitty. It does not cover a cell with text.
func TestIconsTakeTheirRoom(t *testing.T) {
	img := promptShot(t, 40, 24, "\x1b[48;2;255;0;0m          \x1b[0m")
	cell := bounds(img, rgb{255, 0, 0}).Dx() / 10
	for _, r := range []rune{0xf07b, 0xf120, 0xf303, 0xf415, 0xf0ddf, 0xf09a9, 0xe65e} {
		tight := bounds(promptShot(t, 40, 24, "\x1b[38;2;0;255;0m"+string(r)+"\x1b[0mx"), rgb{0, 255, 0})
		roomy := bounds(promptShot(t, 40, 24, "\x1b[38;2;0;255;0m"+string(r)+"\x1b[0m x"), rgb{0, 255, 0})
		if tight.Dx() > cell+2 || tight.Dx() < cell/2 {
			t.Errorf("%U is %d wide in a cell of %d", r, tight.Dx(), cell)
		}
		if roomy.Dx() < tight.Dx() || roomy.Dx() > 2*cell || r == 0xf07b && roomy.Dx() < cell*5/4 {
			t.Errorf("%U is %d wide beside a blank cell, %d beside text, the cell is %d", r, roomy.Dx(), tight.Dx(), cell)
		}
	}
}

// TestPromptShot draws a prompt and a list of files, for a look at them.
func TestPromptShot(t *testing.T) {
	dir := os.Getenv("TUIOS_QA_FRAMES")
	if dir == "" {
		t.Skip("TUIOS_QA_FRAMES is not set")
	}
	line := segment(0xf303, "arch", "255;121;140") + "─" + segment(0xf0dcf, string(rune(0xebdf))+" tuios", "255;121;198") + "─" + segment(0xf417, "main $", "158;206;106") + "─" + segment(0xf07d3, "v1.27.5", "255;121;140") + "─" + segment(0xf099d, "12:29", "187;154;247") + "─" + segment(0xf415, "gaurav", "224;175;104")
	var b strings.Builder
	b.WriteString("╭" + line + "\r\n╰ " + string(rune(0xf0da)) + "\r\n\r\n\x1b[38;2;122;162;247m")
	for _, f := range []struct {
		icon rune
		name string
	}{{0xf15b, "guios"}, {0xe795, "install-web.sh"}, {0xf0ad, "justfile"}, {0xf02d, "LICENSE"}, {0xe609, "README.md"}, {0xf132, "SECURITY.md"}, {0xf313, "tuios.nix"}, {0xf07b, "internal"}} {
		b.WriteString(string(f.icon) + " " + f.name + "\r\n")
	}
	b.WriteString("\x1b[0m\r\n")
	for r := rune(0xe0b0); r <= 0xe0d4; r++ {
		b.WriteString(string(r) + " ")
		if r == 0xe0bf {
			b.WriteString("\r\n")
		}
	}
	keep(t, promptShot(t, 84, 24, b.String()), filepath.Join(dir, "prompt.png"))
}
