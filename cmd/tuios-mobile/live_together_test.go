//go:build mygo0

package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

const togetherWide = 820

func (l *live) middle(c color.RGBA) (x, y float32) {
	l.t.Helper()
	img := l.tt.Image()
	var r image.Rectangle
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if img.RGBAAt(x, y) == c {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if r.Empty() {
		l.shot("failed")
		l.t.Fatalf("%v is not on the screen: %q", c, l.tt.Texts())
	}
	scale := float32(img.Bounds().Dx()) / togetherWide
	return float32(r.Min.X+r.Max.X) / 2 / scale, float32(r.Min.Y+r.Max.Y) / 2 / scale
}

func (l *live) touch(c color.RGBA, long bool) {
	l.t.Helper()
	x, y := l.middle(c)
	l.tt.FingerDown(x, y)
	l.tt.Frame()
	if long {
		l.tt.Advance(700 * time.Millisecond)
		l.tt.Frame()
	}
	l.tt.FingerUp(x, y)
	l.tt.Frame()
	l.rest()
}

func (l *live) pictures() int {
	img, s := l.tt.Image(), l.picture()
	x, n, in := (s.left.Min.X+s.left.Max.X)/2, 0, false
	for y := range img.Bounds().Dy() {
		c := img.RGBAAt(x, y)
		on := c.R == liveLeft.R && c.G == liveLeft.G && c.B == liveLeft.B
		if on && !in {
			n++
		}
		in = on
	}
	return n
}

// TestLivePicturesLinksAndSelection prints two pictures, a link and a word in
// a pane. The person touches the link and chooses the word, the link of the
// device is lost and comes back, and the same works again. A device with only
// the list right sees a box where the picture of a file would be.
func TestLivePicturesLinksAndSelection(t *testing.T) {
	for name, allow := range map[string][]string{"person": nil, "list": {"list"}} {
		t.Run(name, func(t *testing.T) {
			const url = "https://example.com/docs"
			l := startLive(t, togetherWide, 1180, allow...)
			copied := ""
			l.app.Hooks.Copy = func(s string) { copied = s }
			link, word := color.RGBA{1, 90, 160, 255}, color.RGBA{120, 60, 1, 255}
			file, out := filepath.Join(l.base, "picture.png"), filepath.Join(l.base, "out.bin")
			if err := os.WriteFile(file, livePNG(t), 0o600); err != nil {
				t.Fatal(err)
			}
			text := "\x1b[H\x1b[2J$ show build.png\r\n" + kittyChunks("a=T,f=100,i=7,q=2", livePNG(t)) +
				"\r\n$ show " + filepath.Base(file) + "\r\n" + kittyChunks("a=T,f=100,t=f,i=8,q=2", []byte(file)) +
				"\r\nRead the \x1b[48;2;1;90;160m\x1b]8;;" + url + "\x1b\\documentation\x1b]8;;\x1b\\\x1b[0m or choose this \x1b[48;2;120;60;1mword\x1b[0m\r\n"
			if err := os.WriteFile(out, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			l.must("new-window", "-s", liveSession, "--no-focus", "art", "--", "sh", "-c", "cat "+out+"; exec sleep 600")
			l.until("the session is listed", func() bool { return l.tt.HasText(liveSession) })
			for _, s := range []string{liveSession, "art"} {
				l.until(s+" is on the screen", func() bool { return l.tt.HasText(s) })
				if err := l.tt.Click(s); err != nil {
					t.Fatal(err)
				}
				l.rest()
			}
			check := func(when string) {
				t.Helper()
				want := 2
				if allow != nil {
					want = 1
				}
				if !l.within(6*time.Second, func() bool { return l.pictures() == want }) {
					t.Errorf("%s: %d pictures, want %d", when, l.pictures(), want)
				}
				l.rest()
				l.shot(when)
				opened := len(l.tt.OpenedURLs())
				l.touch(link, false)
				if got := l.tt.OpenedURLs(); !slices.Equal(got[min(opened, len(got)):], []string{url}) {
					t.Errorf("%s: a touch on the link opened %q", when, got)
				}
				copied = ""
				l.touch(link, true)
				l.shot(when + "-link-held")
				if copied != url {
					t.Errorf("%s: a long press on the link copied %q", when, copied)
				}
				l.touch(word, true)
				l.shot(when + "-word-held")
				if got := l.tt.HasText("Paste"); got == (allow != nil) {
					t.Errorf("%s: Paste shows: %v", when, got)
				}
				copied = ""
				if err := l.tt.Click("Copy"); err != nil {
					t.Errorf("%s: %v", when, err)
				}
				l.rest()
				if copied != "word" {
					t.Errorf("%s: the selection copied %q", when, copied)
				}
			}
			check("first")
			l.silent.Store(true)
			lost := l.within(20*time.Second, func() bool { return !l.b.Snapshot().Machines[0].Up() })
			l.rest()
			l.shot("lost")
			if got := l.tt.HasText("esc"); got == (allow != nil) {
				t.Errorf("lost: the key bar shows: %v", got)
			}
			if got := l.pictures(); allow == nil && got != 2 || allow != nil && got != 1 {
				t.Errorf("lost: %d pictures", got)
			}
			l.silent.Store(false)
			back := l.within(30*time.Second, func() bool { return l.b.Snapshot().Machines[0].Up() && !l.tt.HasText(phone.Offline) })
			if !lost || !back {
				t.Fatalf("the link: lost %v, back %v", lost, back)
			}
			time.Sleep(2 * time.Second)
			check("again")
		})
	}
}
