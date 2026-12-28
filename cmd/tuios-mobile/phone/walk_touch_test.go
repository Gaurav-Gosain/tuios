//go:build mygo0

package phone

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func fingerOn(a *App, tt *ui.Tester, x, y float32) *fingerRig {
	return &fingerRig{a: a, tt: tt, x: x, y: y}
}

func (f *fingerRig) tap() {
	f.down()
	f.up()
	frames(f.tt)
}

func crop(tt *ui.Tester, r ui.Rect) []byte {
	img := tt.Image()
	var out bytes.Buffer
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		at := img.PixOffset(int(r.X), y)
		out.Write(img.Pix[at : at+4*int(r.W)])
	}
	return out.Bytes()
}

// TestFingerInTheComposer: a drag in a long message scrolls the message and
// not the chat, and a tap opens the keyboard.
func TestFingerInTheComposer(t *testing.T) {
	r := fingerTalk(t, 80)
	d := r.a.draft("thread-" + Route{Machine: "devbox", Session: "web", Window: "w1"}.key())
	var text strings.Builder
	for i := range 20 {
		fmt.Fprintf(&text, "part %02d\n", i)
	}
	*d = text.String() + "end"
	frames(r.tt)
	box, ok := r.tt.Access("Message reader")
	if !ok || box.Bounds.H < 100 {
		t.Fatalf("the message box is %v (shown %v)", box.Bounds, ok)
	}
	b := box.Bounds
	chat := ui.Rect{X: 20, Y: 150, W: 300, H: 300}
	still := crop(r.tt, chat)
	f := fingerOn(r.a, r.tt, b.X+b.W/2, b.Y+b.H*0.75)
	f.tap()
	if on, _ := r.tt.TextInputActive(); !on {
		t.Fatal("a tap does not open the keyboard")
	}
	before := crop(r.tt, b)
	f.down()
	f.drag(0, -80, 12)
	f.rest()
	up := crop(r.tt, b)
	f.up()
	f.rest()
	f.down()
	f.drag(0, 80, 12)
	f.rest()
	down := crop(r.tt, b)
	f.up()
	if bytes.Equal(before, up) && bytes.Equal(up, down) {
		t.Fatal("a drag does not scroll the message")
	}
	if !bytes.Equal(still, crop(r.tt, chat)) {
		t.Fatal("a drag in the message moved the chat")
	}
	if *d != text.String()+"end" {
		t.Fatalf("the message is now %q", *d)
	}
}

// TestFingerOnTheChatSelection: the end of the selection stays with the
// finger, also when the finger holds the edge of the handle, and it stays
// where the finger lifts.
func TestFingerOnTheChatSelection(t *testing.T) {
	for _, off := range []ui.Point{{}, {X: 14, Y: 14}, {X: -14, Y: 10}, {X: 10, Y: -14}} {
		r := safeApp(t, 390, 844)
		r.openReader(t)
		var copied string
		r.a.Hooks.Copy = func(text string) { copied = text }
		at, _ := r.tt.Find(lineOf(2))
		f := fingerOn(r.a, r.tt, at.X+12, at.Y+at.H/2)
		f.tt.FingerDown(f.x, f.y)
		r.pass(610 * time.Millisecond)
		f.up()
		frames(r.tt)
		end, ok := r.tt.Find("Selection end")
		if !ok {
			t.Fatalf("no handle: %q", r.tt.Texts())
		}
		f.x, f.y = end.X+22+off.X, end.Y+22+off.Y
		f.down()
		f.drag(1, 0, 2)
		span := r.a.comment.selection.span
		f.drag(9, 0, 6)
		if s := r.a.comment.selection.span; s.End > span.End+2 || span.End != 4 {
			t.Fatalf("held at %v, the end is at %d and then %d", off, span.End, s.End)
		}
		f.drag(80, 0, 10)
		f.up()
		frames(r.tt)
		click(t, r.tt, "Copy")
		if copied != lineOf(2) {
			t.Fatalf("held at %v, the finger chose %q", off, copied)
		}
	}
}

// TestFingerOnThePaneSelection: a handle keeps the other end where it is and
// never runs ahead of the finger, and a finger that the system takes leaves
// the selection as it shows.
func TestFingerOnThePaneSelection(t *testing.T) {
	for _, off := range []float32{0, 15, -15} {
		f := shell(t, 20, 500)
		f.x = 40
		f.down()
		f.tt.Advance(700 * time.Millisecond)
		frames(f.tt)
		f.up()
		frames(f.tt)
		end, ok := f.tt.Find("Selection end")
		if !ok || f.p.Term().SelectedText() != "line" {
			t.Fatalf("no handle for %q", f.p.Term().SelectedText())
		}
		f.x, f.y = end.X+22+off, end.Y+22+off
		f.down()
		f.drag(1, 0, 2)
		f.drag(48, 0, 12)
		if got := f.p.Term().SelectedText(); len(got) < 9 || len(got) > 11 || !strings.HasPrefix(got, "line 00") {
			t.Fatalf("held %v off, 6 cells of the finger chose %q", off, got)
		}
		f.drag(0, 36, 12)
		got := f.p.Term().SelectedText()
		if strings.Count(got, "\n") != 2 {
			t.Fatalf("2 rows of the finger chose %q", got)
		}
		f.tt.FingerCancel()
		frames(f.tt)
		if again := f.p.Term().SelectedText(); again != got {
			t.Fatalf("a finger that the system took left %q, not %q", again, got)
		}
	}
}

// TestFingerOnTheDivider: the divider stays with the finger and is saved when
// the finger lifts. A finger that the system takes, or that a second one
// joins, puts it back.
func TestFingerOnTheDivider(t *testing.T) {
	for _, end := range []string{"lift", "taken", "second"} {
		a, b, tt := splitView(t, true)
		splitTap(t, tt, "Split")
		splitTap(t, tt, "Below")
		shell := splitWait(t, tt, "shell")
		f := fingerOn(a, tt, shell.X+80, shell.Y-10)
		f.down()
		f.drag(0, 90, 15)
		f.rest()
		at := splitWait(t, tt, "shell")
		if moved := at.Y - shell.Y; moved < 80 || moved > 92 {
			t.Fatalf("90 of the finger moved the divider %v", moved)
		}
		b.mu.Lock()
		saved := b.ratio
		b.mu.Unlock()
		switch end {
		case "lift":
			f.up()
		case "taken":
			tt.FingerCancel()
		case "second":
			tt.Finger(1).Down(f.x+60, f.y+100)
			frames(tt)
			tt.Finger(1).Up(f.x+60, f.y+100)
			f.up()
		}
		for range 20 {
			frames(tt)
			time.Sleep(2 * time.Millisecond)
		}
		b.mu.Lock()
		now := b.ratio
		b.mu.Unlock()
		after := splitWait(t, tt, "shell")
		if end == "lift" {
			if now == saved || after.Y != at.Y {
				t.Fatalf("the finger lifted: ratio %v, divider at %v, not %v", now, after.Y, at.Y)
			}
			continue
		}
		if now != saved || after.Y != shell.Y {
			t.Fatalf("%s: ratio %v, divider at %v, not back at %v", end, now, after.Y, shell.Y)
		}
	}
}

// TestFingerInTheChanges: a drag on the lines scrolls and opens no note, a
// flick goes on, a tap that stops it opens no note, and a tap opens one.
func TestFingerInTheChanges(t *testing.T) {
	for _, w := range []int{393, 1280} {
		h := 852
		if w > 1000 {
			h = 800
		}
		r, _ := reviewApp(t, w, h, twelve()...)
		r.openReview(t, 4)
		name := func(n int) string { return fmt.Sprintf("Added line %d: %s", n, textOf("pkg/file01.go", n)) }
		at, ok := r.tt.Access(name(12))
		if !ok {
			t.Fatalf("line 12 does not show: %q", r.tt.Texts())
		}
		f := fingerOn(r.a, r.tt, at.Bounds.X+at.Bounds.W/2, at.Bounds.Y+at.Bounds.H/2)
		f.down()
		f.drag(0, -120, 24)
		f.rest()
		f.up()
		f.rest()
		now, _ := r.tt.Access(name(12))
		if moved := at.Bounds.Y - now.Bounds.Y; moved < 106 || moved > 122 {
			t.Fatalf("%d wide: 120 of the finger moved the lines %v", w, moved)
		}
		if r.tt.HasText("Save note") {
			t.Fatal("a drag opened a note")
		}
		f.down()
		f.drag(0, 60, 4)
		f.up()
		r.tt.Advance(48 * time.Millisecond)
		r.tt.Frame()
		f.tap()
		if r.tt.HasText("Save note") {
			t.Fatal("the tap that stops a flick opened a note")
		}
		f.rest()
		f.tap()
		if !r.tt.HasText("Save note") {
			t.Fatalf("a tap opened no note: %q", r.tt.Texts())
		}
	}
}

// TestFingerOnTheFiles: a drag on the list of files scrolls it. A pull on the
// top of the sheet moves the sheet with the finger. It closes past a third of
// the way or with a flick, and comes back otherwise.
func TestFingerOnTheFiles(t *testing.T) {
	files := twelve()
	for i := 13; i <= 30; i++ {
		files = append(files, added(fmt.Sprintf("pkg/file%02d.go", i), 1, 4))
	}
	const total = "30 files, +552 -0, against checkpoint 3"
	open := func() (*safeRig, *fingerRig, ui.Rect) {
		r, _ := reviewApp(t, 393, 852, files...)
		r.openReview(t, 4)
		click(t, r.tt, "Files")
		fingerOn(r.a, r.tt, 0, 0).rest()
		at, ok := r.tt.Find(total)
		if !ok {
			t.Fatalf("no list of files: %q", r.tt.Texts())
		}
		return r, fingerOn(r.a, r.tt, 100, at.Y+at.H/2), at
	}
	r, f, title := open()
	row, _ := r.tt.Access("pkg/file06.go")
	f.x, f.y = 100, row.Bounds.Y+20
	f.down()
	f.drag(0, -150, 30)
	f.rest()
	f.up()
	f.rest()
	if now, _ := r.tt.Access("pkg/file06.go"); row.Bounds.Y-now.Bounds.Y < 136 || r.a.jump == nil {
		t.Fatalf("150 of the finger moved the files %v", row.Bounds.Y-now.Bounds.Y)
	}
	for _, c := range []struct {
		name  string
		dy    float32
		steps int
		rest  bool
		open  bool
	}{
		{"a short pull", 60, 20, true, true},
		{"a long pull", 420, 40, true, false},
		{"a flick", 120, 5, false, false},
	} {
		r, f, title = open()
		f.down()
		f.drag(0, c.dy, c.steps)
		if at, ok := r.tt.Find(total); !ok || at.Y-title.Y < c.dy-12 {
			t.Fatalf("%s: the finger went %v and the sheet %v to %v (shown %v)", c.name, c.dy, title.Y, at.Y, ok)
		}
		if c.rest {
			f.rest()
		}
		f.up()
		for range 4 {
			f.rest()
		}
		at, ok := r.tt.Find(total)
		if ok != c.open || ok && at.Y != title.Y {
			t.Fatalf("%s: the sheet is open %v at %v, want %v at %v", c.name, ok, at.Y, c.open, title.Y)
		}
		if !ok {
			click(t, r.tt, "Files")
			f.rest()
			if again, ok := r.tt.Find(total); !ok || again.Y != title.Y {
				t.Fatalf("%s: the sheet opens again at %v (shown %v), not %v", c.name, again.Y, ok, title.Y)
			}
		}
	}
}

// TestFingerOnAPage: a comment goes to the part under the finger, and a drag
// chooses no part.
func TestFingerOnAPage(t *testing.T) {
	r := previewApp(t)
	r.page.el = PageElement{Role: "button", Words: "Pay", Selector: "#pay", Path: "/checkout", Width: 393, Height: 660, Box: [4]float64{0.1, 0.2, 0.9, 0.3}}
	r.openShop(t)
	click(t, r.tt, "Comment on the page")
	layer, ok := r.tt.Access("Tap the part that you mean")
	if !ok {
		t.Fatalf("no page to tap: %q", r.tt.Texts())
	}
	b := layer.Bounds
	f := fingerOn(r.a, r.tt, b.X+b.W/4, b.Y+b.H/2)
	f.down()
	f.drag(0, 60, 10)
	f.up()
	f.rest()
	if r.page.x != 0 {
		t.Fatalf("a drag chose the part at %v, %v", r.page.x, r.page.y)
	}
	f.y = b.Y + b.H/2
	f.tap()
	until(t, r.tt, "the comment does not open", func() bool { _, ok := r.tt.Access("Send"); return ok })
	if r.page.x < 0.24 || r.page.x > 0.26 || r.page.y < 0.49 || r.page.y > 0.51 {
		t.Fatalf("the tap is at %v, %v of the page", r.page.x, r.page.y)
	}
}

// TestFingerOnTheMenuSheet: a pull that starts on a choice moves the menu with
// the finger and chooses nothing. A short pull comes back, a long one closes.
func TestFingerOnTheMenuSheet(t *testing.T) {
	f := shell(t, 20, 50)
	open := func() ui.Rect {
		click(t, f.tt, "Pane menu")
		f.rest()
		at, ok := f.tt.Find("Larger text")
		if !ok {
			t.Fatalf("no menu: %q", f.tt.Texts())
		}
		return at
	}
	size := f.a.fontScale
	home := open()
	for _, c := range []struct {
		dy   float32
		open bool
	}{{50, true}, {330, false}} {
		f.x, f.y = home.X+20, home.Y+home.H/2
		f.down()
		f.drag(0, c.dy, 30)
		if at, ok := f.tt.Find("Larger text"); !ok || at.Y-home.Y < c.dy-12 {
			t.Fatalf("the finger went %v and the menu %v to %v (shown %v)", c.dy, home.Y, at.Y, ok)
		}
		f.rest()
		f.up()
		for range 4 {
			f.rest()
		}
		at, ok := f.tt.Find("Larger text")
		if ok != c.open || ok && at.Y != home.Y || (f.a.menu != "") != c.open {
			t.Fatalf("a pull of %v left the menu open %v at %v, home is %v", c.dy, ok, at.Y, home.Y)
		}
	}
	if f.a.fontScale != size {
		t.Fatal("a pull chose Larger text")
	}
	if again := open(); again != home {
		t.Fatalf("the menu opens again at %v, not %v", again, home)
	}
}

// TestFingerAtTheEdgeOfAnExcerpt: a handle that rests at the edge of a long
// paragraph scrolls it to its end in small steps, and the selection follows.
func TestFingerAtTheEdgeOfAnExcerpt(t *testing.T) {
	b, a, tt := talkApp(t, 3, 393, 852)
	var text strings.Builder
	for i := range 80 {
		fmt.Fprintf(&text, "Part %02d of the message. ", i)
	}
	b.entries[0].Text = text.String()
	openReader(t, b, tt)
	f := fingerOn(a, tt, 60, 300)
	f.down()
	tt.Advance(700 * time.Millisecond)
	frames(tt)
	f.up()
	frames(tt)
	if a.comment == nil || a.comment.selection == nil {
		t.Fatalf("no selection: %q", tt.Texts())
	}
	q := a.comment.selection
	q.scroll.Y = 0
	q.span = ui.TextInputRange{Start: 0, End: 4}
	frames(tt)
	end, ok := tt.Find("Selection end")
	if !ok {
		t.Fatalf("no handle: %q", tt.Texts())
	}
	f.x, f.y = end.X+22, end.Y+22
	f.down()
	f.drag(40, 668-f.y, 30)
	was, from := q.scroll.Y, q.span.End
	for range 40 {
		tt.Advance(17 * time.Millisecond)
		tt.Frame()
		if step := q.scroll.Y - was; step < 0 || step > 13 {
			t.Fatalf("one frame scrolled %v, from %v to %v", step, was, q.scroll.Y)
		}
		was = q.scroll.Y
	}
	if was < 120 || q.span.End <= from {
		t.Fatalf("a handle at the edge scrolled to %v, and the end went from %d to %d", was, from, q.span.End)
	}
	f.up()
	was = q.scroll.Y
	f.rest()
	if q.scroll.Y != was {
		t.Fatalf("the excerpt goes on from %v to %v after the finger", was, q.scroll.Y)
	}
}
