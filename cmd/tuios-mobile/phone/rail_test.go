package phone

import (
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestReadingHeader(t *testing.T) {
	a := New(&artBackend{}, Hooks{}, Settings{})
	state := readingState{}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.talkHeader(c, a.Style(), Route{Title: "forecast"}, Row{}, true, &state)
			ui.Text(c, "Start of list")
		})
	}, 390, 200)
	full, _ := tt.Find("Start of list")
	state.compact = true
	frames(tt)
	compact, ok := tt.Find("Start of list")
	if !ok || full.Y-compact.Y < 24 || !tt.HasText("forecast") {
		t.Fatalf("list starts at %v, was %v: %q", compact.Y, full.Y, tt.Texts())
	}
	for _, label := range []string{"Terminal", "Conversation menu", "Back"} {
		b, ok := tt.Access(label)
		if !ok || b.Bounds.W < 44 || b.Bounds.H < 44 {
			t.Fatalf("%s target: %+v", label, b)
		}
	}
}

func TestReadingBarsKeepPlace(t *testing.T) {
	b, a, tt := talkApp(t, 90, 393, 852)
	openReader(t, b, tt)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tr := reader(a)
	draft := a.draft("thread-" + tr.r.key())
	*draft = "First line\nSecond line"
	frames(tt)
	text, y := top(t, tt)
	tt.FingerDown(164, 250)
	tt.FingerMove(164, 270)
	tt.FingerMove(164, 360)
	frames(tt)
	if !tr.reading.compact || tt.HasText("Quiet · web") || !tt.HasText("reader") {
		t.Fatalf("bars did not shrink: %+v %q", tr.reading, tt.Texts())
	}
	wantAt(t, tt, "shrinking the bars", text, y+90)
	tt.FingerMove(164, 340)
	frames(tt)
	if tr.reading.compact || !tt.HasText("Quiet · web") {
		t.Fatalf("small reverse pan: %+v", tr.reading)
	}
	wantAt(t, tt, "expanding the bars", text, y+70)
	tt.FingerUp(164, 340)
	tt.Scroll(150, 300, 0, -200)
	frames(tt)
	if !tr.reading.compact {
		t.Fatal("did not shrink again")
	}
	text, y = top(t, tt)
	tt.FingerDown(100, 300)
	tt.FingerUp(100, 300)
	frames(tt)
	if tr.reading.compact || *draft != "First line\nSecond line" {
		t.Fatalf("after tap: %+v, %q", tr.reading, *draft)
	}
	wantAt(t, tt, "tapping to expand", text, y)
	tt.Scroll(150, 300, 0, -200)
	frames(tt)
	click(t, tt, "Jump to the latest message")
	if tr.reading.compact || !tr.list.AtEnd() {
		t.Fatal("did not expand at the end")
	}
}

// Every other block is a message from the person.
func railApp(t *testing.T, n int) (*talkBackend, *talk, *ui.Tester) {
	t.Helper()
	b, a, tt := talkApp(t, 2*n, 393, 852)
	for i := 0; i < len(b.entries); i += 2 {
		b.entries[i].Role = "user"
	}
	openReader(t, b, tt)
	return b, reader(a), tt
}

func TestMessageRail(t *testing.T) {
	for _, n := range []int{1, 2, 12} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			_, tr, tt := railApp(t, n)
			tt.UseScreenReader()
			frames(tt)
			prev, ok := tt.Access("Previous message of mine")
			if !ok || prev.Bounds.W < 44 {
				t.Fatalf("previous: %+v", prev)
			}
			next, ok := tt.Access("Next message of mine")
			if !ok {
				t.Fatal("next action missing")
			}
			x, y := prev.Bounds.X+1, next.Bounds.Y
			tt.FingerDown(x, y)
			if n < 3 {
				if tr.rail.drag {
					t.Fatal("a short conversation took the press")
				}
				tt.FingerCancel()
				return
			}
			tt.FingerMove(x, prev.Bounds.Y+30)
			if !tt.HasText("Message 2 of 12") || !tt.HasText(lineOf(3)) || !tr.list.AtEnd() {
				t.Fatalf("preview: %q", tt.Texts())
			}
			tt.FingerCancel()
			frames(tt)
			if tr.rail.drag || !tr.list.AtEnd() {
				t.Fatal("cancel moved the list")
			}
			tt.FingerDown(x, y)
			tt.FingerMove(x, prev.Bounds.Y+30)
			tt.FingerUp(x, prev.Bounds.Y+30)
			frames(tt)
			if !tt.HasText(lineOf(3)) || tr.list.AtEnd() || tr.rail.drag || tt.HasText("Message 2 of 12") {
				t.Fatalf("after release: %q", tt.Texts())
			}
		})
	}
}

func TestMessageRailPrepend(t *testing.T) {
	b, tr, tt := railApp(t, 90)
	prev, _ := tt.Access("Previous message of mine")
	x, y := prev.Bounds.X+30, prev.Bounds.Y+1
	tt.FingerDown(x, y+100)
	tt.FingerMove(x, y)
	if !tt.HasText("Message 1 of 50 loaded") || !tr.busy {
		t.Fatalf("older: %q", tt.Texts())
	}
	close(b.older)
	until(t, tt, "older page", func() bool { return len(tr.rail.rows) == 90 })
	if !tt.HasText("Message 41 of 90") || !tt.HasText(lineOf(81)) {
		t.Fatalf("page changed the preview: %q", tt.Texts())
	}
	tt.FingerUp(x, y)
	frames(tt)
	if !tt.HasText(lineOf(81)) {
		t.Fatalf("release lost the message: %q", tt.Texts())
	}
}

func TestMessageRailDense(t *testing.T) {
	_, tr, tt := railApp(t, 1)
	entries := make([]appui.Entry, 2000)
	for i := range entries {
		entries[i] = appui.Entry{ID: fmt.Sprint(i + 1), Role: "user", Kind: "text", Text: lineOf(i + 1)}
	}
	tr.conv.Take(appui.Page{Entries: entries, Reset: true})
	tr.rail = messageRail{}
	frames(tt)
	prev, _ := tt.Access("Previous message of mine")
	next, _ := tt.Access("Next message of mine")
	x, y := prev.Bounds.X+22, next.Bounds.Y
	tt.FingerDown(x, y)
	if !tt.HasText("Message 1001 of 2000") {
		t.Fatalf("middle: %q", tt.Texts())
	}
	tt.FingerMove(x-60, y)
	for i := 1; i <= 8; i++ {
		tt.FingerMove(x-60, y+float32(i)*8)
		if !tt.HasText(fmt.Sprintf("Message %d of 2000", 1001+i)) {
			t.Fatalf("fine drag: %q", tt.Texts())
		}
	}
	tt.FingerUp(x-60, y+64)
	tt.Advance(100 * time.Millisecond)
	if !tt.HasText(lineOf(1009)) {
		t.Fatalf("release: %q", tt.Texts())
	}
}
