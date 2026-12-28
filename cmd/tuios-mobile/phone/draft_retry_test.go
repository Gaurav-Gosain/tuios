package phone

import (
	"errors"
	"testing"
	"time"
)

func TestDraftRetryKeepsLatestText(t *testing.T) {
	disk := &keptFiles{}
	h := disk.hooks()
	keep := h.Keep
	failures, attempts := 0, 0
	h.Keep = func(name string, data []byte) error {
		if name == keptDrafts {
			attempts++
			if failures > 0 {
				failures--
				return errors.New("full")
			}
		}
		return keep(name, data)
	}
	r := newTalk(t, 0, 393, 852, h)
	page, thread := pageDraft+readerAt.key(), talkDraft+readerAt.key()
	a := r.a
	a.draft(page).Set("queued comment")
	a.draft(thread).Set("old message")
	if err := a.saveDrafts(); err != nil {
		t.Fatal(err)
	}
	failures, attempts = 2, 0
	a.draft(page).Set("")
	a.keepDrafts()
	r.Advance(draftSettle)
	a.draft(thread).Set("new message")
	a.keepDrafts()
	r.Advance(draftSettle)
	if failures != 0 || attempts != 2 {
		t.Fatalf("wanted two failed writes, got %d attempts", attempts)
	}
	r.Advance(20 * time.Second)
	restart := func(want string) {
		t.Helper()
		boot := New(r.b, h, Settings{})
		if got := boot.draft(page).Peek(); got != "" {
			t.Errorf("restart restored queued comment %q", got)
		}
		if got := boot.draft(thread).Peek(); got != want {
			t.Errorf("restart restored %q, want %q", got, want)
		}
	}
	restart("new message")
	if attempts != 3 || a.draftsOff != nil {
		t.Fatalf("recovery made %d attempts, timer pending %t", attempts, a.draftsOff != nil)
	}
	failures = 1
	a.draft(thread).Set("intermediate")
	a.keepDrafts()
	r.Advance(draftSettle)
	a.draft(thread).Set("newest message")
	a.keepDrafts()
	r.Advance(draftSettle)
	restart("newest message")
	r.Advance(time.Minute)
	restart("newest message")
	if attempts != 5 || a.draftsOff != nil {
		t.Fatalf("superseded retry ran, attempts %d", attempts)
	}

	failures = 2
	a.draft(thread).Set("last edit")
	a.keepDrafts()
	r.Advance(draftSettle)
	r.Advance(5 * time.Second)
	if failures != 0 || attempts != 7 {
		t.Fatalf("after retry got %d attempts", attempts)
	}
	a.SetAway(true)
	r.Frame()
	restart("last edit")
	if attempts != 8 || a.draftsOff != nil {
		t.Fatalf("leaving the app made %d attempts", attempts)
	}
}
