package phone_test

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func TestProjectShowsLongAgentNames(t *testing.T) {
	const title = "restore-session-after-wifi-disconnect"
	r := projects(t, thePhone, func(b *phonetest.Backend) { b.Machines[0].State.Agents[0].Name = title })
	b, ok := r.Find(title)
	if !ok || b.H < 36 {
		t.Fatalf("long name got one line: %v", b)
	}
}

func TestBoardShowsTheWholeQuestion(t *testing.T) {
	r := theBoard(t, device{"landscape", 1024, 768, 24, 0, 20, 0})
	const question = "Quarantine TestUploadRetry, or fix the race in the upload queue?"
	r.shows(question)
	b, ok := r.Find(question)
	if !ok || b.H < 70 {
		t.Fatalf("question ends after three lines: %v", b)
	}
}

func TestFilesKeepsMachineOrder(t *testing.T) {
	r := open(t, thePhone)
	r.walk("More", "Files")
	y := float32(0)
	for _, name := range []string{"devbox", "laptop", "build-01"} {
		b, ok := r.AccessNamed(name)
		if !ok || b.Bounds.Y <= y {
			t.Errorf("machine %s at %v after %g", name, b.Bounds, y)
		}
		y = b.Bounds.Y
		if _, ok := r.AccessNamed("Home folder on " + name); !ok {
			t.Errorf("home folder does not name %s", name)
		}
	}
}

func TestSettingsShowsTheColorControlsTogether(t *testing.T) {
	r := open(t, thePhone)
	r.settings()
	b, ok := r.Find("Gray")
	if !ok || b.Y+b.H > thePhone.h-thePhone.bottom-96 {
		t.Errorf("color control at %v", b)
	}
}

func TestNewNamesTheFolderThatChanges(t *testing.T) {
	r := openNew(t, thePhone)
	r.shows("The agent changes your files")
	r.sees("The agent changes your files in web")
}

func TestNewNamesTheFolderAboveTheButtons(t *testing.T) {
	r := openNew(t, device{"landscape", 1024, 768, 24, 0, 20, 0})
	r.shows("The agent changes your files")
	b, ok := r.Find("The agent changes your files in web")
	btn, found := r.AccessNamed("Open Claude")
	if !ok || !found || b.Y+b.H+20 > btn.Bounds.Y {
		t.Fatalf("folder at %v fades under the buttons at %v", b, btn.Bounds)
	}
}

func TestNewChoicesFrame(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		r := open(t, thePhone, (*phonetest.Backend).AnswerStarts)
		r.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		r.Burst(func() {
			if err := r.Click("New"); err != nil {
				t.Fatal(err)
			}
		})
		box, found := r.Find("Work on a copy")
		if (found && box.H > 0) != reduced {
			t.Errorf("first layout of the copy switch at %v, reduced motion %v", box, reduced)
		}
		r.Frame()
		if box, ok := r.Find("Work on a copy"); !ok || box.H <= 0 {
			t.Errorf("missing copy switch in the second layout: %v", box)
		}
		r.sees("New agent")
	}
}

func TestReviewLinesFrame(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		r := open(t, thePhone, func(b *phonetest.Backend) { b.AddChanges(phonetest.Changes()...) })
		r.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		to := reader()
		to.Kind = phone.RouteReview
		r.a.Open(to, false)
		has := func(prefix string) bool {
			for _, x := range r.AccessAll() {
				if strings.HasPrefix(x.Name, prefix) {
					return true
				}
			}
			return false
		}
		first, next := "Added line 39:", "Added line 44:"
		for until := time.Now().Add(3 * time.Second); !has(first) && time.Now().Before(until); {
			runtime.Gosched()
			r.Frame()
		}
		if !has(first) || has(next) != reduced {
			t.Errorf("unexpected first frame of Changes with reduced motion %v", reduced)
		}
		r.Frame()
		if !has(next) {
			t.Error("missing changed line on the next frame")
		}
	}
}

func TestNewSheetCoversThePageWhileItRises(t *testing.T) {
	r := open(t, thePhone, (*phonetest.Backend).AnswerStarts)
	if err := r.Click("New"); err != nil {
		t.Fatal(err)
	}
	r.Advance(96 * time.Millisecond)
	title, ok := r.Find("New agent")
	if !ok || title.Y >= thePhone.h-80 {
		t.Fatalf("missing rising sheet: %v", title)
	}
	moving := r.Image()
	r.settle()
	still := r.Image()
	for y := int(title.Y) + 30; y < int(thePhone.h)-30; y++ {
		if moving.RGBAAt(9, y) != still.RGBAAt(9, y) {
			t.Fatalf("the page shows through at y=%d: %v, want %v", y, moving.RGBAAt(9, y), still.RGBAAt(9, y))
		}
	}
}
