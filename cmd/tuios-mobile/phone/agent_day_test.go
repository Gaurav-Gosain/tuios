package phone_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestHomeAnswerStartsWriting checks that Answer on a text question takes the next keystroke.
func TestHomeAnswerStartsWriting(t *testing.T) {
	r := open(t, anIPhone, func(b *phonetest.Backend) {
		b.Prompts = map[string]dc.Prompt{"w3": {Found: true, PromptID: "which", Message: b.Machines[0].State.Items[1].Summary, Actions: []string{"text"}}}
	})
	r.tap("Answer")
	r.until("the answer field", func() bool { return r.named("Answer flaky-tests") })
	if on, _ := r.TextInputActive(); !on {
		t.Fatal("Answer needs another tap to start writing")
	}
	r.Type("Fix the race.")
	r.Advance(phone.AskSettle)
	r.settle()
	r.tap("Send")
	r.until("the answer", func() bool {
		for _, v := range r.b.Acts() {
			if strings.HasPrefix(v, "answer devbox api w3 which text Fix the race.") {
				return true
			}
		}
		return false
	})
}

// TestPhotoFromDraft checks that the photo picker adds a picture to the message in progress.
func TestPhotoFromDraft(t *testing.T) {
	pic := pngOf(t, 320, 240)
	sent := make(chan dc.QueuedPrompt, 1)
	p := plusAt(t, anIPhone, phone.Hooks{Pick: func(int) ([][]byte, error) { return [][]byte{pic}, nil }}, func(b *phonetest.Backend) {
		b.OnQueue = func(_ string, q dc.QueuedPrompt) (string, error) { sent <- q; return "q1", nil }
	})
	p.talk()
	p.write(talkField, "Check the spacing.")
	p.tap("Add photos")
	p.until("the picture", func() bool {
		button, ok := p.AccessNamed("Send")
		return p.named("Remove the picture") && ok && !button.Disabled
	})
	p.sees("To billing-split on devbox")
	if p.named("Add photos") || !p.named(plusName) {
		t.Fatal("the draft should keep only the plus button for more attachments")
	}
	p.tap("Send")
	p.until("the message", func() bool { return len(sent) > 0 })
	q := <-sent
	if q.Window != "w4" || q.Text != "Check the spacing." || len(q.Images) != 1 || !bytes.Equal(q.Images[0], pic) {
		t.Fatalf("sent %q and %d pictures to %q", q.Text, len(q.Images), q.Window)
	}
}

// TestReviewFromReading checks the shortcut, the draft and the reading position across a review.
func TestReviewFromReading(t *testing.T) {
	r := openBilling(t, anIPhone, 1, func(b *phonetest.Backend) {
		b.Talks["w4"] = appui.Page{Entries: phonetest.CountedTalk(96), Cursor: "end"}
		b.AddChanges(phonetest.Changes()...)
	})
	r.until("the messages", func() bool { return r.a.ChatHeight() > 0 })
	r.write(talkField, "Keep the title.")
	r.Scroll(ui.Point{X: 165, Y: 385}, 0, -1100)
	r.Advance(time.Second)
	r.sees("Latest")
	var text string
	var top float32
	for _, s := range r.Texts() {
		if y, ok := r.Find(s); ok && strings.Contains(s, phonetest.Counted) && y.Y > 150 && y.Y < 555 {
			text, top = s, y.Y
			break
		}
	}
	if text == "" {
		t.Fatal("no line in view")
	}
	r.tap("Review changes")
	r.shows("token.go")
	r.tap("Back")
	r.sees("Keep the title.")
	if y, ok := r.Find(text); !ok || y.Y != top {
		t.Fatalf("line at %g moved to %v", top, y)
	}
}

// TestSendWhileReading leaves the older line in place until the reader chooses Latest.
func TestSendWhileReading(t *testing.T) {
	r := openBilling(t, anIPhone, 1, func(b *phonetest.Backend) {
		b.Talks["w4"] = appui.Page{Entries: phonetest.CountedTalk(96), Cursor: "end"}
	})
	r.until("the messages", func() bool { return r.a.ChatHeight() > 0 })
	r.Scroll(ui.Point{X: 165, Y: 385}, 0, -1100)
	r.Advance(time.Second)
	r.write(talkField, "Check this line.")
	r.sees("Latest")
	r.tap("Send")
	r.until("the message", func() bool { return len(r.called("queue")) == 1 })
	r.sees("Latest")
	r.tap("Jump to the latest message")
	r.hides("Latest")
}
