package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var liveText = "\x1b[H\x1b[2J" +
	"\x1b[1mbold\x1b[0m \x1b[3mitalic\x1b[0m \x1b[2mfaint\x1b[0m \x1b[9mstrike\x1b[0m \x1b[7mreverse\x1b[0m [\x1b[8mhidden\x1b[0m]\r\n\r\n" +
	"\x1b[4msingle\x1b[0m \x1b[4:2mdouble\x1b[0m \x1b[4:3mcurly\x1b[0m \x1b[4:4mdotted\x1b[0m \x1b[4:5mdashed\x1b[0m\r\n\r\n" +
	"\x1b[4:3;58:2::255:80:80mred curl\x1b[0m \x1b[4;58;5;42mgreen line\x1b[0m \x1b[4m   \x1b[0m spaces\r\n\r\n" +
	"\x1b[31mansi\x1b[0m \x1b[38;5;208mindexed\x1b[0m \x1b[38;2;90;200;250mtrue color\x1b[0m \x1b[48;5;24mbackground\x1b[0m\r\n\r\n" +
	"你好|日本語|가나| wide\r\n\r\n" + string([]rune{0xe0b0, ' ', 0xf07b, ' ', 0xf121, ' ', 0xe702}) + " icons  ─│┌┘ box\r\n\r\n" +
	"\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\ end\r\n\r\n\x1b[6 q\x1b]12;#ff8800\x1b\\cursor "

func (l *live) termPixels() *image.RGBA {
	img := l.tt.Image()
	b := img.Bounds()
	return img.SubImage(image.Rect(b.Min.X, b.Min.Y+100, b.Max.X, b.Max.Y-140)).(*image.RGBA)
}

func differs(a, b *image.RGBA) (n int, at image.Rectangle) {
	r := a.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				n++
				at = at.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return n, at
}

// TestLiveTextStaysAsItWas prints every text style, wide characters, icons
// and a cursor shape in a pane. The pane looks the same after it opens again.
func TestLiveTextStaysAsItWas(t *testing.T) {
	l := startLive(t, 820, 1180)
	id, other := l.openPane("art")
	p := filepath.Join(l.base, "out.bin")
	if err := os.WriteFile(p, []byte(liveText), 0o600); err != nil {
		t.Fatal(err)
	}
	l.typed("art", "cat "+p+"; exec sleep 60")
	orange := func() bool {
		img := l.termPixels()
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if c := img.RGBAAt(x, y); c.R > 220 && c.G > 110 && c.G < 150 && c.B < 40 {
					return true
				}
			}
		}
		return false
	}
	if !l.within(4*time.Second, orange) {
		l.shot("text-live")
		t.Fatal("the cursor does not have the color of the program")
	}
	l.rest()
	l.shot("text-live")
	before := l.termPixels()
	l.reopenPane(id, other, "art")
	l.within(4*time.Second, orange)
	l.rest()
	l.shot("text-again")
	if n, at := differs(before, l.termPixels()); n > 0 {
		t.Errorf("%d pixels differ after the pane opens again, in %v", n, at)
	}
}
