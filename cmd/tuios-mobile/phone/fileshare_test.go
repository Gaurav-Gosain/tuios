package phone_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const sayWhat = "Say what to do with it"

// TestSharedTextArrivesOnce: the machine takes the words and its answer is
// lost. The app asks about the same message again, and the agent and the
// instructions stay as the person gave them.
func TestSharedTextArrivesOnce(t *testing.T) {
	for _, path := range []bool{false, true} {
		got := make(chan dc.QueuedPrompt, 8)
		r := open(t, aPhone, func(b *phonetest.Backend) {
			b.OnQueue = func(_ string, q dc.QueuedPrompt) (string, error) {
				if q.Sending != nil {
					_ = q.Sending("one")
				}
				got <- q
				return "", errors.New("reply lost")
			}
		})
		want := "shared words"
		if path {
			want = "/home/me/src/web/README.md"
			r.walk("More", "Files", "web", "README.md", "Send to an agent")
		} else {
			r.a.IncomingText(want)
		}
		r.walk("flaky-tests, api on devbox, needs you")
		r.write(sayWhat, "Read this first")
		r.walk("Send to flaky-tests")
		r.until("the message", func() bool { return len(got) > 0 })
		r.settle()
		q := <-got
		if q.ID == "" || q.Window != "w3" || q.Text != "Read this first\n"+want {
			t.Errorf("queued %q for %s with the id %q", q.Text, q.Window, q.ID)
		}
		if r.HasText(sayWhat) || r.named("Send to auth-refresh") {
			t.Error("the sheet came back for a message that can be there already")
		}
	}
}

// TestSendWaitsForAChoice: the agent that the person chose leaves. No other one
// gets the words in its place.
func TestSendWaitsForAChoice(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			r.a.IncomingText("shared words")
			r.walk("flaky-tests, api on devbox, needs you")
			r.b.Change(func() {
				m := &r.b.Machines[0]
				m.State.Agents = slices.DeleteFunc(slices.Clone(m.State.Agents), func(a dc.Agent) bool { return a.Name == "flaky-tests" })
			})
			r.a.Redraw()
			r.shows("The agent that you chose has left. Choose another one.")
			_ = r.Click("Send")
			r.settle()
			if r.queued() != 0 {
				t.Error("the words went to an agent that nobody chose")
			}
			r.walk("auth-refresh, web on devbox, needs you", "Send to auth-refresh")
			r.until("the message", func() bool { return r.queued() == 1 })
		})
	}
}

// TestProjectFilesComeBack: the link drops while the app asks for the folder of
// a project. The page opens by itself when the machine is back.
func TestProjectFilesComeBack(t *testing.T) {
	r := projects(t, aPhone, func(*phonetest.Backend) {})
	r.tap("Menu of web, devbox · ~/src/web")
	r.b.Change(func() { r.b.Fail = errors.New("no answer") })
	r.tap("Files")
	r.shows("Open the home folder")
	r.b.Change(func() { r.b.Machines[0] = phonetest.Down(r.b.Machines[0]) })
	r.a.Redraw()
	r.settle()
	r.b.Change(func() { r.b.Fail, r.b.Machines = nil, phonetest.New().Machines })
	r.a.Redraw()
	r.shows("README.md")
	n := 0
	for _, c := range r.b.Calls() {
		if strings.HasPrefix(c, "windows devbox web") {
			n++
		}
	}
	if n > 3 {
		t.Errorf("the app asked %d times for the folder", n)
	}
}
