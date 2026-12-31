package phone

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestOnlyMyMessagesHaveMarks(t *testing.T) {
	c := &talk{}
	page := chatPage(4)
	for _, i := range []int{1, 3} {
		page.Entries[i].Image = &transcriptview.Image{Width: 32, Height: 32}
	}
	c.conv.Take(page)
	c.turns(false, false)
	if !slices.Equal(c.marks.keys, []string{"0", "2"}) {
		t.Errorf("marks include replies: %v", c.marks.keys)
	}
	if markSpacing < 12 {
		t.Errorf("the marks are only %d points apart", markSpacing)
	}
}

func TestFirstHistoryFrameOnlyBuildsVisibleRows(t *testing.T) {
	r := openTalk(t, 0, 393, 852)
	r.until("an empty conversation", func() bool { return r.HasText("No messages yet.") })
	c := r.talk()
	page := chatPage(2000)
	for i := range page.Entries {
		page.Entries[i].Text = lineOf(i + 1)
	}
	page.Reset = true
	r.a.change(func() { r.a.takeTalk(c, page, "", "") })
	r.Frame()
	first, last := c.list.Visible()
	if first < 1 || last != len(c.rows) {
		t.Fatalf("visible rows %d to %d of %d", first, last, len(c.rows))
	}
	texts := r.Texts()
	for _, row := range c.rows[:first] {
		if at := c.at[row.key]; at != nil && row.kind != rowFoot && slices.Contains(texts, at.entry.Text) {
			t.Fatalf("built offscreen message %q on arrival", at.entry.Text)
		}
	}
}

func TestAnswerMovesTheNextCardIntoPlace(t *testing.T) {
	first := heldBash("r1", "ls")
	next := otherAgent(heldBash("r2", "touch build"))
	for _, reduced := range []bool{false, true} {
		r := askApp(t, 393, 852, first, next)
		r.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		r.settle()
		y := func() float32 {
			b, ok := r.Find("writer")
			if !ok {
				t.Fatalf("missing next card: %q", r.Texts())
			}
			return b.Y
		}
		start := y()
		r.items(next)
		r.Frame()
		r.Advance(80 * time.Millisecond)
		mid := y()
		r.ClickAt(centre(r.at("Allow once")))
		r.Advance(124 * time.Millisecond)
		end := y()
		r.answers()
		if end >= start || !reduced && (mid <= end || mid >= start) || reduced && mid != end {
			t.Errorf("second card at %g, %g and %g, reduced motion %v", start, mid, end, reduced)
		}
	}
}

func TestFineDragReachesAdjacentMessagesInOneGroup(t *testing.T) {
	r := openTalk(t, 2, 393, 852)
	c := r.talk()
	page := chatPage(2000)
	page.Reset = true
	r.a.change(func() { r.a.takeTalk(c, page, "", "") })
	r.settle()
	top, ok := r.AccessNamed("Previous message of mine")
	if !ok {
		t.Fatal("missing mark rail")
	}
	for _, at := range []float32{.5, .75} {
		p := top.Bounds.Center()
		p.Y = top.Bounds.Y + top.Bounds.H*at
		r.FingerDown(p)
		r.Frame()
		i := int(500 * at)
		if !r.HasText("Message " + itoa(i+1) + " of 1000") {
			t.Fatalf("missing preview for message %d", i+1)
		}
		p.X = top.Bounds.X - 20
		r.FingerMove(p)
		for j := 1; j <= 4; j++ {
			p.Y += 8
			r.FingerMove(p)
			r.Frame()
			if !r.HasText("Message " + itoa(i+j+1) + " of 1000") {
				t.Fatalf("drag skipped message %d", i+j+1)
			}
		}
		r.FingerUp(p)
		r.settle()
		if c.marks.current != c.marks.keys[i+4] {
			t.Errorf("moved to %q, want %q", c.marks.current, c.marks.keys[i+4])
		}
	}
}
