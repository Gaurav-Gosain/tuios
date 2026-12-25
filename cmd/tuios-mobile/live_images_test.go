package main

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

var (
	liveLeft  = color.NRGBA{R: 255, G: 0, B: 200, A: 255}
	liveRight = color.NRGBA{R: 0, G: 220, B: 120, A: 255}
)

const (
	pictureW = 160
	pictureH = 80
)

func livePicture() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, pictureW, pictureH))
	for y := range pictureH {
		for x := range pictureW {
			c := liveLeft
			if x >= pictureW/2 {
				c = liveRight
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func livePNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, livePicture()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func kittyChunks(keys string, data []byte) string {
	const size = 1024
	s := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	for first := true; first || s != ""; first = false {
		n := min(size, len(s))
		more := 0
		if n < len(s) {
			more = 1
		}
		if first {
			fmt.Fprintf(&b, "\x1b_G%s,m=%d;%s\x1b\\", keys, more, s[:n])
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, s[:n])
		}
		s = s[n:]
	}
	return b.String()
}

func liveSixel() string {
	var b strings.Builder
	fmt.Fprintf(&b, "\x1bPq\"1;1;%d;%d#1;2;100;0;78#2;2;0;86;47", pictureW, pictureH)
	for y := 0; y < pictureH; y += 6 {
		bits := byte('~')
		if left := pictureH - y; left < 6 {
			bits = '?' + byte(1<<left-1)
		}
		fmt.Fprintf(&b, "#1!%d%c#2!%d%c-", pictureW/2, bits, pictureW/2, bits)
	}
	b.WriteString("\x1b\\")
	return b.String()
}

func placeholders(id, cols, rows int) string {
	var b strings.Builder
	for r := range rows {
		fmt.Fprintf(&b, "\x1b[38;5;%dm", id)
		for c := range cols {
			b.WriteRune(kitty.Placeholder)
			b.WriteRune(kitty.Diacritic(r))
			b.WriteRune(kitty.Diacritic(c))
		}
		b.WriteString("\x1b[39m\r\n")
	}
	return b.String()
}

type seenPicture struct {
	left, right image.Rectangle
	pixels      int
}

func (l *live) picture() seenPicture {
	img := l.tt.Image()
	var s seenPicture
	near := func(a uint8, b uint8) bool { return max(a, b)-min(a, b) <= 6 }
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			at := image.Rect(x, y, x+1, y+1)
			switch {
			case near(c.R, liveLeft.R) && near(c.G, liveLeft.G) && near(c.B, liveLeft.B):
				s.left = s.left.Union(at)
				s.pixels++
			case near(c.R, liveRight.R) && near(c.G, liveRight.G) && near(c.B, liveRight.B):
				s.right = s.right.Union(at)
				s.pixels++
			}
		}
	}
	return s
}

func (s seenPicture) whole() bool {
	if s.left.Empty() || s.right.Empty() || s.left.Max.X > s.right.Min.X+1 || s.left.Dy() < 20 {
		return false
	}
	all := s.left.Union(s.right)
	ratio := float64(all.Dx()) / float64(all.Dy())
	return ratio > 1.7 && ratio < 2.3 && s.pixels > all.Dx()*all.Dy()*9/10
}

func (l *live) within(d time.Duration, ok func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		l.draw()
		if ok() {
			return true
		}
	}
	return false
}

func (l *live) typed(window, text string) {
	l.t.Helper()
	if _, err := l.b.Do(l.machine, "send-text", map[string]any{"session": liveSession, "window": window, "text": text, "submit": true}); err != nil {
		l.t.Fatal(err)
	}
}

func (l *live) show(id, name string) {
	l.t.Helper()
	l.app.Open(phone.Route{Machine: l.machine, Session: liveSession, Window: id, Title: name}, false)
	l.until(name+" is on the screen", func() bool { _, ok := l.tt.AccessNamed("Terminal " + name); return ok })
	l.rest()
}

func (l *live) openPane(name string) (id, other string) {
	l.t.Helper()
	id, other = l.newPane(name, 0), l.newPane("other", 0)
	l.show(id, name)
	l.enlarge(name)
	return id, other
}

func (l *live) enlarge(name string) {
	l.t.Helper()
	if _, ok := l.tt.AccessNamed("Enlarge " + name); !ok {
		return
	}
	from := time.Now()
	if err := l.tt.Click("Enlarge " + name); err != nil {
		l.shot("enlarge-covered")
		l.until("Enlarge takes a tap", func() bool { return l.tt.Click("Enlarge "+name) == nil })
		l.t.Logf("Enlarge was covered for %v: %q", time.Since(from), l.tt.Texts())
	}
	l.rest()
}

func (l *live) reopenPane(id, other, name string) {
	l.t.Helper()
	l.show(other, "other")
	l.until("the pane is off the screen", func() bool { return l.picture().pixels == 0 })
	l.rest()
	l.show(id, name)
}

// TestLiveImages shows one picture in a pane by each way a program can send
// it. The picture is on the tablet, whole and in its shape, and it is there
// again after the pane is opened a second time.
func TestLiveImages(t *testing.T) {
	data := livePNG(t)
	raw := livePicture().Pix
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	_, _ = z.Write(raw)
	_ = z.Close()
	size := fmt.Sprintf("s=%d,v=%d", pictureW, pictureH)
	cases := []struct {
		name string
		out  func(dir string) string
	}{
		{"direct-png", func(string) string { return kittyChunks("a=T,f=100,i=7,q=2", data) + "\r\n" }},
		{"direct-raw", func(string) string { return kittyChunks("a=T,f=32,o=z,q=2,"+size, packed.Bytes()) + "\r\n" }},
		{"upload-then-place", func(string) string {
			return kittyChunks("a=t,f=100,i=9,q=2", data) + "\x1b_Ga=p,i=9,c=16,r=4,q=2\x1b\\\r\n"
		}},
		{"file", func(dir string) string {
			p := filepath.Join(dir, "picture.png")
			if err := os.WriteFile(p, data, 0o600); err != nil {
				t.Fatal(err)
			}
			return kittyChunks("a=T,f=100,t=f,i=11,q=2", []byte(p)) + "\r\n"
		}},
		{"shared-memory", func(dir string) string {
			name := filepath.Base(dir) + "-tl"
			if err := os.WriteFile("/dev/shm/"+name, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove("/dev/shm/" + name) })
			return kittyChunks("a=T,f=32,t=s,i=12,q=2,"+size, []byte(name)) + "\r\n"
		}},
		{"placeholders", func(string) string {
			return kittyChunks("a=T,U=1,f=100,i=42,c=16,r=4,q=2", data) + placeholders(42, 16, 4)
		}},
		{"sixel", func(string) string { return liveSixel() + "\r\n" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := startLive(t, 820, 1180)
			id, other := l.openPane("art")
			p := filepath.Join(l.base, "out.bin")
			if err := os.WriteFile(p, []byte("\x1b[H\x1b[2J"+c.out(l.base)), 0o600); err != nil {
				t.Fatal(err)
			}
			l.typed("art", "cat "+p)
			live := l.within(4*time.Second, func() bool { return l.picture().whole() })
			l.rest()
			l.shot("live")
			t.Logf("RESULT %-18s live %v %+v", c.name, live, l.picture())
			l.reopenPane(id, other, "art")
			again := l.within(3*time.Second, func() bool { return l.picture().whole() })
			l.shot("again")
			t.Logf("RESULT %-18s after opening again %v %+v", c.name, again, l.picture())
			l.typed("art", "seq 1 6")
			l.rest()
			scrolled := l.picture().whole()
			l.typed("art", "clear")
			gone := l.within(3*time.Second, func() bool { return l.picture().pixels == 0 })
			t.Logf("RESULT %-18s with text under it %v, gone after clear %v", c.name, scrolled, gone)
			if !live || !again || !scrolled || !gone {
				t.Errorf("%s: live %v, again %v, with text %v, cleared %v", c.name, live, again, scrolled, gone)
			}
		})
	}
}

const askScript = `import os, select, sys, termios, tty
old = termios.tcgetattr(0)
tty.setraw(0)
os.write(1, b"\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\\x1b]11;?\x1b\\\x1b[c")
got = b""
while select.select([0], [], [], 2)[0]:
    got += os.read(0, 4096)
    if b"\x1b[?" in got and got.endswith(b"c"):
        break
termios.tcsetattr(0, termios.TCSANOW, old)
open(sys.argv[1], "wb").write(got)
`

func (l *live) ask(name string) string {
	l.t.Helper()
	script, out := filepath.Join(l.base, "ask.py"), filepath.Join(l.base, name)
	if err := os.WriteFile(script, []byte(askScript), 0o600); err != nil {
		l.t.Fatal(err)
	}
	l.typed("art", "python3 "+script+" "+out+".new; mv "+out+".new "+out)
	var got []byte
	l.until("the program has its answer", func() bool {
		var err error
		got, err = os.ReadFile(out)
		return err == nil
	})
	return string(got)
}

// TestLiveImageAnswers asks from a program in a pane whether pictures can be
// shown: with only the tablet, and with the tablet beside a desktop terminal
// that draws none.
func TestLiveImageAnswers(t *testing.T) {
	l := startLive(t, 820, 1180)
	l.openPane("art")
	yes := func(what, got string) {
		t.Helper()
		t.Logf("RESULT %-20s %q", what, got)
		if !strings.Contains(got, "\x1b_Gi=31;OK") {
			t.Errorf("%s: a program is not told that Kitty pictures show", what)
		}
		if !strings.Contains(got, ";4;") && !strings.Contains(got, ";4c") {
			t.Errorf("%s: a program is not told that sixel pictures show", what)
		}
	}
	got := l.ask("tablet")
	yes("tablet only", got)
	if !strings.Contains(got, "\x1b]11;rgb:") {
		t.Error("tablet only: a program is not told the background")
	}
	desk := exec.Command("script", "-qfc", l.bin+" attach "+liveSession, "/dev/null")
	desk.Env = append(append([]string{}, l.env...), "TERM=xterm-256color", "COLUMNS=120", "LINES=40")
	in, err := desk.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := desk.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = desk.Process.Kill()
		_ = desk.Wait()
	})
	time.Sleep(3 * time.Second)
	l.rest()
	yes("desktop and tablet", l.ask("both"))
}
