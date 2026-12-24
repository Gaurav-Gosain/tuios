//go:build mygo0

package phone

import (
	"strconv"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type talkRig struct {
	*fingerRig
	b *talkBackend
}

func fingerTalk(t *testing.T, entries int) *talkRig {
	t.Helper()
	b, a, tt := talkApp(t, entries, 393, 852)
	openReader(t, b, tt)
	return &talkRig{&fingerRig{a: a, tt: tt, x: 60, y: 300}, b}
}

func (r *talkRig) near(t *testing.T) (string, float32) {
	t.Helper()
	r.tt.Frame()
	for i := len(r.b.entries); i > 0; i-- {
		if at, ok := r.tt.Find(lineOf(i)); ok && at.Y > r.y-60 && at.Y <= r.y {
			return lineOf(i), at.Y
		}
	}
	t.Fatalf("no message under the finger: %q", r.tt.Texts())
	return "", 0
}

// TestFingerScrollsTheChat: a message stays under the finger, slow or quick,
// up and down, also on its own text.
func TestFingerScrollsTheChat(t *testing.T) {
	for _, steps := range []int{25, 100} {
		r := fingerTalk(t, 120)
		for _, dy := range []float32{250, -120} {
			text, before := r.near(t)
			start := r.y
			r.down()
			r.drag(0, dy, steps)
			r.rest()
			at, ok := r.tt.Find(text)
			if moved := at.Y - before; !ok || moved < dy-14 || moved > dy+14 {
				t.Fatalf("%d frames: a drag of %v moved the message %v (shown %v)", steps, dy, moved, ok)
			}
			r.up()
			r.rest()
			if again, _ := r.tt.Find(text); again.Y != at.Y {
				t.Fatalf("the message went from %v to %v after the finger lifted", at.Y, again.Y)
			}
			r.y = start
		}
	}
}

// TestFlickInTheChat: the text goes on after a flick, a tap stops it and does
// no more, and the button goes back to the end.
func TestFlickInTheChat(t *testing.T) {
	r := fingerTalk(t, 120)
	text, before := r.near(t)
	r.down()
	r.drag(0, 200, 5)
	r.up()
	r.tt.Advance(80 * time.Millisecond)
	r.tt.Frame()
	if at, ok := r.tt.Find(text); ok && at.Y < before+220 {
		t.Fatalf("a flick moved the message %v", at.Y-before)
	}
	r.y = 300
	r.down()
	held, at := r.near(t)
	r.up()
	r.rest()
	if again, _ := r.tt.Find(held); again.Y != at {
		t.Fatalf("the tap left %s at %v, not %v", held, again.Y, at)
	}
	if on, _ := r.tt.TextInputActive(); on {
		t.Fatal("the tap opened the keyboard")
	}
	click(t, r.tt, "Jump to the latest message")
	r.rest()
	if _, ok := r.tt.Find(lineOf(120)); !ok {
		t.Fatalf("the button does not go to the end: %q", r.tt.Texts())
	}
}

// TestChatStaysUnderTheFingerAsItGrows: neither new messages at the end nor
// older ones at the top move what the person reads.
func TestChatStaysUnderTheFingerAsItGrows(t *testing.T) {
	r := fingerTalk(t, appui.TranscriptPage+60)
	first := appui.TranscriptPage + 60 - appui.TranscriptPage + 1
	for range 60 {
		if _, ok := r.tt.Find(lineOf(first + 2)); ok {
			break
		}
		r.y = 300
		r.down()
		r.drag(0, 400, 10)
		r.rest()
		r.up()
	}
	r.y = 300
	r.down()
	r.drag(0, 20, 4)
	text, before := r.near(t)
	r.b.grow(2)
	r.b.mark(9)
	reads := r.b.reads
	close(r.b.older)
	until(t, r.tt, "nothing was read", func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.reads > reads+1 })
	frames(r.tt)
	if at, ok := r.tt.Find(text); !ok || at.Y < before-1 || at.Y > before+1 {
		t.Fatalf("%s went from %v to %v (shown %v) as messages came", text, before, at.Y, ok)
	}
	r.drag(0, 60, 10)
	if at, ok := r.tt.Find(text); !ok || at.Y < before+50 || at.Y > before+70 {
		t.Fatalf("the drag went on with %s at %v, not %v", text, at.Y, before+60)
	}
}

// TestFingerOnTheMessageMarks: the marks at the side show the message of mine
// under the finger and go to it as the finger lifts, but not when the system
// takes the finger.
func TestFingerOnTheMessageMarks(t *testing.T) {
	for _, taken := range []bool{false, true} {
		b, a, tt := talkApp(t, 90, 393, 852)
		b.mu.Lock()
		for i := range b.entries {
			if i%10 == 0 {
				b.entries[i].Role, b.entries[i].Kind, b.entries[i].Text = "user", "text", "Ask "+strconv.Itoa(i)
			}
		}
		b.mu.Unlock()
		openReader(t, b, tt)
		marks := tt.Access
		last, ok := marks("Next message of mine")
		if !ok {
			t.Fatalf("no marks: %q", tt.Texts())
		}
		r := &fingerRig{a: a, tt: tt, x: last.Bounds.X + last.Bounds.W/2, y: last.Bounds.Y + last.Bounds.H - 6}
		r.down()
		r.drag(0, -(2*last.Bounds.H - 12), 20)
		if !tt.HasText("Message 1 of ") {
			t.Fatalf("the finger shows no message: %q", tt.Texts())
		}
		if taken {
			tt.FingerCancel()
		} else {
			r.up()
		}
		r.rest()
		frames(tt)
		if tt.HasText("Message 1 of ") {
			t.Fatal("the message stays after the finger")
		}
		if at, ok := tt.Find("Ask 0"); ok == taken {
			t.Fatalf("taken %v: the first message is at %v (shown %v)", taken, at, ok)
		}
	}
}

// TestLongPressInTheChatChoosesAWord: a finger held on a message offers to
// copy the word under it, and the chat does not move.
func TestLongPressInTheChatChoosesAWord(t *testing.T) {
	r := fingerTalk(t, 120)
	text, before := r.near(t)
	at, _ := r.tt.Find(text)
	r.x, r.y = at.X+15, at.Y+at.H/2
	r.down()
	r.tt.Advance(700 * time.Millisecond)
	frames(r.tt)
	r.up()
	frames(r.tt)
	click(t, r.tt, "Copy")
	if got := r.tt.Clipboard(); got != "Line" {
		t.Fatalf("a long press on the first word copied %q", got)
	}
	if now, _ := r.tt.Find(text); now.Y != before {
		t.Fatalf("the text went from %v to %v", before, now.Y)
	}
}
