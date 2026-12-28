package phone

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func (r *talkRig) at() ui.Point { return ui.Point{X: r.x, Y: r.y} }

// drag moves the finger by dx and dy in steps of a frame.
func (r *talkRig) drag(dx, dy float32, steps int) {
	for range steps {
		r.x += dx / float32(steps)
		r.y += dy / float32(steps)
		r.FingerMove(r.at())
		r.Advance(16 * time.Millisecond)
	}
}

// near is the line under the finger, and where it is.
func (r *talkRig) near() (string, float32) {
	r.t.Helper()
	for i := len(r.b.entries); i > 0; i-- {
		if at, ok := r.Find(lineOf(i)); ok && at.Y > r.y-60 && at.Y <= r.y {
			return lineOf(i), at.Y
		}
	}
	r.t.Fatalf("no message under the finger: %q", r.Texts())
	return "", 0
}

// TestFingerScrollsTheChat: a message stays under the finger, slow or quick, up
// and down, also on its own text.
func TestFingerScrollsTheChat(t *testing.T) {
	for _, steps := range []int{25, 100} {
		r := openTalk(t, 120, 1280, 800)
		r.x = 700
		for _, dy := range []float32{250, -120} {
			text, before := r.near()
			start := r.y
			r.FingerDown(r.at())
			r.drag(0, dy, steps)
			r.settle()
			at, ok := r.Find(text)
			if moved := at.Y - before; !ok || moved < dy-14 || moved > dy+14 {
				t.Fatalf("%d frames: a drag of %v moved the message %v (shown %v)", steps, dy, moved, ok)
			}
			r.FingerUp(r.at())
			r.settle()
			if again, _ := r.Find(text); again.Y != at.Y {
				t.Fatalf("the message went from %v to %v after the finger lifted", at.Y, again.Y)
			}
			r.y = start
		}
	}
}

// TestFlickInTheChat: the text goes on after a flick, a tap stops it and does
// no more, and the button goes back to the end.
func TestFlickInTheChat(t *testing.T) {
	r := openTalk(t, 120, 393, 852)
	text, before := r.near()
	r.FingerDown(r.at())
	r.drag(0, 200, 5)
	r.FingerUp(r.at())
	r.Advance(80 * time.Millisecond)
	if at, ok := r.Find(text); ok && at.Y < before+205 {
		t.Fatalf("a flick moved the message %v", at.Y-before)
	}
	r.y = 400
	r.FingerDown(r.at())
	r.Advance(16 * time.Millisecond)
	held, _ := r.near()
	r.FingerUp(r.at())
	r.settle()
	if _, ok := r.Find(held); !ok {
		t.Fatalf("the tap let %s go on: %q", held, r.Texts())
	}
	if on, _ := r.TextInputActive(); on {
		t.Fatal("the tap opened the keyboard")
	}
	r.tap("Jump to the latest message")
	if _, ok := r.Find(lineOf(120)); !ok {
		t.Fatalf("the button does not go to the end: %q", r.Texts())
	}
}

// TestChatStaysUnderTheFingerAsItGrows: neither new messages at the end nor
// older ones at the top move what the person reads.
func TestChatStaysUnderTheFingerAsItGrows(t *testing.T) {
	r := openTalk(t, appui.TranscriptPage+60, 1280, 800)
	r.x = 700
	for range 60 {
		if first := ui.Untrack(func() int { f, _ := r.talk().list.Visible(); return f }); first <= talkNearTop {
			break
		}
		r.y = 300
		r.FingerDown(r.at())
		r.drag(0, 400, 10)
		r.settle()
		r.FingerUp(r.at())
		r.settle()
	}
	r.y = 300
	r.FingerDown(r.at())
	r.drag(0, 20, 4)
	text, before := r.near()
	r.b.grow(2)
	r.b.mark(9)
	close(r.b.older)
	r.until("both reads", func() bool { return len(r.talk().conv.Entries) == appui.TranscriptPage+62 })
	r.settle()
	r.wantAt("messages came", text, before)
	r.drag(0, 60, 10)
	if at, ok := r.Find(text); !ok || at.Y < before+50 || at.Y > before+70 {
		t.Fatalf("the drag went on with %s at %v, not %v", text, at.Y, before+60)
	}
}

// TestLongPressInTheChatChoosesAWord: a finger held on a message offers to copy
// the word under it, and the chat does not move.
func TestLongPressInTheChatChoosesAWord(t *testing.T) {
	r := openTalk(t, 120, 393, 852)
	text, before := r.near()
	at, _ := r.Find(text)
	r.x, r.y = at.X+15, at.Y+at.H/2
	r.FingerDown(r.at())
	r.Advance(700 * time.Millisecond)
	r.FingerUp(r.at())
	r.settle()
	if menu, _ := r.EditMenu(); len(menu) == 0 {
		t.Fatalf("no menu over the word: %q", r.Texts())
	}
	if !r.Command("copy") || r.Clipboard() != "Line" {
		t.Fatalf("a long press on the first word copied %q", r.Clipboard())
	}
	if now, _ := r.Find(text); now.Y != before {
		t.Fatalf("the text went from %v to %v", before, now.Y)
	}
}

// TestReadingBarsKeepPlace: on a phone the bars get small while the person
// reads back, and a touch brings them back. The text under the finger stays
// under it.
func TestReadingBarsKeepPlace(t *testing.T) {
	r := openTalk(t, 90, 393, 852)
	r.settle()
	name := func() ui.Rect { i, _ := r.AccessByRole(ui.RoleHeading, "reader"); return i.Bounds }
	words := name()
	r.x, r.y = 164, 350
	text, y := r.near()
	r.FingerDown(r.at())
	r.drag(0, 100, 10)
	r.settle()
	ready := func() bool { _, ok := r.AccessNamed("Ready · web"); return ok }
	if !r.talk().reading.Peek() || ready() || !r.HasText("reader") {
		t.Fatalf("the bars did not shrink: %q", r.Texts())
	}
	if now := name(); now.H == 0 || now.Y+now.H > words.Y+words.H {
		t.Errorf("the name went down from %v to %v", words, now)
	}
	for _, label := range []string{"Terminal", "Conversation menu", "Back"} {
		b, ok := r.AccessNamed(label)
		if !ok || b.Bounds.W < 44 || b.Bounds.H < 44 {
			t.Errorf("%s is %v in the small bar (shown %v)", label, b.Bounds, ok)
		}
	}
	at, _ := r.Find(text)
	if d := at.Y - y; d < 80 || d > 101 {
		t.Errorf("a drag of 100 moved the text %v", d)
	}
	r.drag(0, -30, 6)
	r.settle()
	if r.talk().reading.Peek() || !ready() {
		t.Fatalf("the finger turned back and the bars stay small: %q", r.Texts())
	}
	r.FingerUp(r.at())
	r.settle()
	r.scroll(-200)
	if !r.talk().reading.Peek() {
		t.Fatal("the bars did not shrink again")
	}
	r.x, r.y = 100, 400
	r.FingerDown(r.at())
	r.FingerUp(r.at())
	r.settle()
	if r.talk().reading.Peek() {
		t.Fatal("a touch does not bring the bars back")
	}
}

// marked is a conversation of n questions and answers.
func marked(t *testing.T, n int, prep ...func(*talkBack)) *talkRig {
	t.Helper()
	return openTalk(t, 2*n, 393, 852, append(prep, func(b *talkBack) {
		for i := 0; i < len(b.entries); i += 2 {
			b.entries[i].Role = "user"
		}
	})...)
}

// TestMessageMarks: a finger on the marks shows the message of mine under it
// and goes there as it lifts, but not when the system takes the finger. A short
// conversation has no marks, and its buttons stay for a screen reader.
func TestMessageMarks(t *testing.T) {
	for _, n := range []int{1, 2, 12} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			r := marked(t, n)
			r.UseScreenReader()
			r.settle()
			prev, ok := r.AccessNamed("Previous message of mine")
			if !ok || prev.Bounds.W < 44 {
				t.Fatalf("previous: %+v", prev)
			}
			next, ok := r.AccessNamed("Next message of mine")
			if !ok {
				t.Fatal("no next message")
			}
			x, y := prev.Bounds.X+1, next.Bounds.Y
			to := ui.Point{X: x, Y: prev.Bounds.Y + (next.Bounds.Y+next.Bounds.H-prev.Bounds.Y)*1.5/float32(n)}
			r.FingerDown(ui.Point{X: x, Y: y})
			r.settle()
			if n < marksLeast {
				if r.HasText("Message 1 of") {
					t.Fatal("a short conversation took the press")
				}
				r.FingerCancel()
				return
			}
			r.FingerMove(to)
			r.settle()
			if !r.HasText("Message 2 of 12") || !r.HasText(lineOf(3)) || !ui.Untrack(r.talk().list.AtEnd) {
				t.Fatalf("preview: %q", r.Texts())
			}
			r.FingerCancel()
			r.settle()
			if r.HasText("Message 2 of 12") || !ui.Untrack(r.talk().list.AtEnd) {
				t.Fatal("a finger that the system took moved the list")
			}
			r.FingerDown(ui.Point{X: x, Y: y})
			r.FingerMove(to)
			r.FingerUp(to)
			r.settle()
			if !r.HasText(lineOf(3)) || ui.Untrack(r.talk().list.AtEnd) || r.HasText("Message 2 of 12") {
				t.Fatalf("after release: %q", r.Texts())
			}
		})
	}
}

// TestMessageMarksLoadOlder: a finger at the first mark loads the page before.
// The message under the finger stays the one it shows.
func TestMessageMarksLoadOlder(t *testing.T) {
	r := marked(t, 90)
	prev, _ := r.AccessNamed("Previous message of mine")
	x, y := prev.Bounds.X+30, prev.Bounds.Y+1
	r.FingerDown(ui.Point{X: x, Y: y + 100})
	r.FingerMove(ui.Point{X: x, Y: y})
	r.settle()
	if !r.HasText("Message 1 of 50 loaded") || !r.talk().busy {
		t.Fatalf("older: %q", r.Texts())
	}
	close(r.b.older)
	r.until("the older page", func() bool { return len(r.talk().marks.keys) == 90 })
	if !r.HasText("Message 41 of 90") || !r.HasText(lineOf(81)) {
		t.Fatalf("the page changed the preview: %q", r.Texts())
	}
	r.FingerUp(ui.Point{X: x, Y: y})
	r.settle()
	if !r.HasText(lineOf(81)) {
		t.Fatalf("the release lost the message: %q", r.Texts())
	}
}

// TestManyMessageMarks: with more messages than marks, a finger that goes to
// the left of the marks chooses each message in turn.
func TestManyMessageMarks(t *testing.T) {
	r := marked(t, 1)
	entries := make([]appui.Entry, 2000)
	for i := range entries {
		entries[i] = appui.Entry{ID: strconv.Itoa(i + 1), Role: "user", Kind: "text", Text: lineOf(i + 1)}
	}
	r.a.change(func() {
		tr := r.talk()
		tr.conv.Take(appui.Page{Entries: entries, Reset: true})
		tr.rowRevision++
		tr.marks = messageMarks{}
	})
	r.settle()
	prev, _ := r.AccessNamed("Previous message of mine")
	next, _ := r.AccessNamed("Next message of mine")
	x, y := prev.Bounds.X+22, next.Bounds.Y
	r.FingerDown(ui.Point{X: x, Y: y})
	r.settle()
	if !r.HasText("Message 1001 of 2000") {
		t.Fatalf("middle: %q", r.Texts())
	}
	r.FingerMove(ui.Point{X: x - 60, Y: y})
	for i := 1; i <= 8; i++ {
		r.FingerMove(ui.Point{X: x - 60, Y: y + float32(i)*8})
		r.Frame()
		if !r.HasText(fmt.Sprintf("Message %d of 2000", 1001+i)) {
			t.Fatalf("fine drag: %q", r.Texts())
		}
	}
	r.FingerUp(ui.Point{X: x - 60, Y: y + 64})
	r.settle()
	if !r.HasText(lineOf(1009)) {
		t.Fatalf("release: %q", r.Texts())
	}
}

// TestHoldAMessage: a long press on what the person wrote gives a menu, and
// Quote puts the message over the message box.
func TestHoldAMessage(t *testing.T) {
	r := openTalk(t, 1, 393, 852, func(b *talkBack) { b.entries[0].Role = "user" })
	text := strings.TrimSpace(r.b.entries[0].Text)
	hold := func() {
		t.Helper()
		at, ok := r.Find(text)
		if !ok {
			t.Fatalf("no message: %q", r.Texts())
		}
		p := ui.Point{X: at.X + 10, Y: at.Y + 8}
		r.FingerDown(p)
		r.Advance(900 * time.Millisecond)
		r.FingerUp(p)
		r.settle()
	}
	hold()
	r.tap("Quote")
	quotes := func(n int) func() bool {
		return func() bool { return len(r.a.attachedAt(readerAt).comments) == n }
	}
	r.until("the quote", quotes(1))
	if x := r.a.attachedAt(readerAt); x.comments[0].Quote != text {
		t.Fatalf("the quotes are %+v, want %q", x.comments, text)
	}
	hold()
	r.tap("Select")
	r.tap("Quote")
	r.until("the quote of the sheet", quotes(2))
}

type picturesBack struct{ *talkBack }

func (picturesBack) Call(string, string, map[string]any, any) error { return nil }

// TestQuotesWhileBusy: a quote that comes while the message box saves, listens
// or adds pictures waits for the end of it.
func TestQuotesWhileBusy(t *testing.T) {
	for _, c := range []struct {
		name  string
		start func(r *talkRig)
		want  []string
	}{
		{"saves", func(r *talkRig) { r.a.quoteHere("first") }, []string{"first", "second", "third"}},
		{"listens", func(r *talkRig) { r.a.form.kept.Voice = true; r.a.speakTo(readerAt) }, []string{"second", "third"}},
		{"adds pictures", func(r *talkRig) { r.a.addPhotos(r.a.plusOf(readerAt)) }, []string{"second", "third"}},
		{"adds no pictures", func(r *talkRig) { r.a.addPhotos(r.a.plusOf(readerAt)) }, []string{"second", "third"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := openTalk(t, 1, 393, 852)
			r.a.B = picturesBack{r.b}
			end := make(chan struct{})
			r.a.Hooks.Dictate = func() (string, error) { <-end; return "words", nil }
			r.a.Hooks.Pick = func(int) ([][]byte, error) {
				<-end
				if c.name == "adds pictures" {
					return [][]byte{{1}}, nil
				}
				return nil, nil
			}
			c.start(r)
			r.a.quoteHere("second")
			r.a.quoteHere("third")
			close(end)
			x := r.a.attachedAt(readerAt)
			r.until("the quotes", func() bool { return x.busy == "" && len(x.comments) >= len(c.want) })
			for i, q := range x.comments {
				if q.Quote != c.want[i] {
					t.Errorf("quote %d is %q, want %q", i, q.Quote, c.want[i])
				}
			}
			if c.name == "adds pictures" && len(x.pics) != 1 {
				t.Errorf("%d pictures, want 1", len(x.pics))
			}
		})
	}
}
