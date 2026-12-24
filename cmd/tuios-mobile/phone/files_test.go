package phone_test

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (r *rig) walk(names ...string) {
	r.t.Helper()
	for _, n := range names {
		r.until(n, func() bool { return r.touch(n) == nil })
		r.settle()
	}
}

func (r *rig) asked(call string) {
	r.t.Helper()
	r.until(call, func() bool { return slices.Contains(r.f.Calls(), call) })
}

func (r *rig) never(verb string) {
	r.t.Helper()
	for _, c := range r.f.Calls() {
		if strings.HasPrefix(c, verb+" ") {
			r.t.Errorf("the app asked %q", c)
		}
	}
}

// TestFolderToFile: a touch on a file opens it, beside the list on a tablet and
// over it on a phone, and Back goes the same way.
func TestFolderToFile(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			r.walk("More", "Files", "web", "README.md")
			r.shows("The site and its sign-in.")
			beside := r.HasText("login-screen.png")
			if beside != (d.name == aTablet.name) {
				t.Errorf("the list beside the file: %v", beside)
			}
			r.back()
			if d.name == aPhone.name {
				r.sees("login-screen.png")
				r.back()
			}
			r.sees("Home folder")
			r.back()
			r.sees("Add a machine")
		})
	}
}

// TestLockedFolder: without the right, a file does not open and the page says
// how to allow it. A folder still opens.
func TestLockedFolder(t *testing.T) {
	r := open(t, aPhone)
	asked := make(chan string, 1)
	r.a.Hooks.AskAccess = func(machine, access string) (string, error) {
		asked <- machine + " " + access
		return "refused", nil
	}
	r.walk("More", "Files", "infra")
	r.shows("You see names, not content")
	_ = r.Click("main.tf")
	r.settle()
	r.never("view")
	r.hides("Send files here")
	r.walk("Ask build-01 to allow it")
	r.shows("The answer on build-01 was No.")
	if got := <-asked; got != "build-01 files" {
		t.Errorf("asked for %q", got)
	}
	r.walk("modules")
	r.asked("open build-01 /srv/infra/modules")
}

// TestFolderThatTakesNoFiles says it before the touch, and leads to one that
// does.
func TestFolderThatTakesNoFiles(t *testing.T) {
	r := open(t, aPhone)
	r.f.Access["devbox"] = files.Access{Files: true, Roots: []string{"/home/me/Downloads"}}
	r.walk("More", "Files", "web")
	r.shows("This folder takes no files from this device.")
	r.hides("Send files here")
	r.walk("More for README.md")
	r.hides("Rename")
	r.hides("Move to the trash")
	r.back()
	r.walk("Open ~/Downloads")
	r.asked("open devbox /home/me/Downloads")
}

func TestTrashHasUndo(t *testing.T) {
	r := open(t, aPhone)
	r.walk("More", "Files", "web", "More for README.md", "Move to the trash")
	r.asked("trash devbox /home/me/src/web/README.md")
	r.walk("Undo")
	r.asked("untrash devbox /home/me/src/web/README.md")
}

func TestBackClosesTheMenuOfAFileFirst(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			r.walk("More", "Files", "web", "More for README.md")
			r.shows("Rename")
			r.back()
			r.hides("Rename")
			r.sees("login-screen.png")
		})
	}
}

// TestSaveOpensTheDialogWhenTheFileIsHere: right after the touch the dialog
// comes by itself. Later the person does something else, and a line tells it.
func TestSaveOpensTheDialogWhenTheFileIsHere(t *testing.T) {
	for _, late := range []bool{false, true} {
		r := open(t, aPhone)
		now := phonetest.Now
		r.a.Now = func() time.Time { return now }
		r.walk("More", "Files", "web", "README.md", "Save to this device")
		r.until("the copy", func() bool { return len(r.f.Copies()) == 1 })
		r.asked("get devbox /home/me/src/web/README.md save")
		r.never("save")
		if late {
			now = now.Add(time.Minute)
		}
		c := r.f.Copies()[0]
		c.State, c.Done = "done", c.Size
		r.f.Set([]files.Copy{c})
		if late {
			r.shows("README.md is here.")
			r.never("save")
			continue
		}
		r.asked("save README.md")
	}
}

func given(state string) files.Copy {
	return files.Copy{TransferRow: session.TransferRow{ID: "g1", Name: "photo.jpg", State: state, Size: 10, Final: "/tmp/drop/photo.jpg", Dst: session.Endpoint{Host: "devbox", Path: "/tmp/drop/photo.jpg"}},
		For: files.ToAgent, Group: "g", Say: "Fix this", Agent: files.Agent{Machine: "devbox", Session: "web", Window: "w1", Name: "auth-refresh", Harness: "claude-code"}}
}

func (r *rig) queued() int {
	n := 0
	for _, c := range r.b.Calls() {
		if strings.HasPrefix(c, "queue ") {
			n++
		}
	}
	return n
}

// TestAgentHearsOnceWhenAllFilesAreThere: the message goes when the last file
// is there, and one time only.
func TestAgentHearsOnceWhenAllFilesAreThere(t *testing.T) {
	r := open(t, aPhone)
	second := given("running")
	second.ID = "g2"
	r.f.Set([]files.Copy{given("done"), second})
	r.settle()
	if n := r.queued(); n != 0 {
		t.Fatalf("%d messages before the last file", n)
	}
	second.State = "done"
	r.f.Set([]files.Copy{given("done"), second})
	r.shows("auth-refresh has 2 files.")
	r.a.FilesChanged()
	r.settle()
	if n := r.queued(); n != 1 {
		t.Fatalf("%d messages", n)
	}
}

// TestMessageThatMayHaveArrivedWaitsForThePerson: after a restart in the middle
// of a send, the app does not send the message again by itself.
func TestMessageThatMayHaveArrivedWaitsForThePerson(t *testing.T) {
	r := open(t, aPhone)
	c := given("done")
	c.Tried = true
	r.f.Set([]files.Copy{c})
	r.settle()
	if n := r.queued(); n != 0 {
		t.Fatalf("%d messages without the person", n)
	}
	r.walk("More", "Transfers")
	r.shows("may not have the message")
	r.walk("Send it again")
	r.until("the message", func() bool { return r.queued() == 1 })
}

func TestTransfersAct(t *testing.T) {
	r := open(t, aPhone)
	r.f.Set(phonetest.Copying())
	r.walk("More", "Transfers", "Keep both")
	r.asked("answer c5 keep-both")
	r.walk("Pause trace.zip")
	r.asked("pause c1")
	r.walk("Stop 3 files")
	for _, id := range []string{"c2", "c3", "c4"} {
		r.asked("cancel " + id)
	}
	r.walk("Choose a folder")
	r.asked("open build-01 ")
}

// TestProgressKeepsTheButton: numbers that change do not take the button away
// from under a finger.
func TestProgressKeepsTheButton(t *testing.T) {
	r := open(t, aPhone)
	list := phonetest.Copying()[:1]
	r.f.Set(list)
	r.walk("More", "Transfers")
	b, ok := r.AccessNamed("Pause trace.zip")
	if !ok {
		t.Fatal("no Pause")
	}
	r.FingerDown(b.Bounds.Center())
	list = slices.Clone(list)
	list[0].Done += 20_000_000
	r.f.Set(list)
	r.Frame()
	r.sees("68 of 120 MB")
	r.FingerUp(b.Bounds.Center())
	r.asked("pause c1")
}

// TestIncomingFiles: files of another app show where they can go. Closing the
// sheet drops them.
func TestIncomingFiles(t *testing.T) {
	taken := []files.Taken{{Name: "a.png", Path: "/app/out/a.png", Size: 1000}, {Name: "b.png", Path: "/app/out/b.png", Size: 1000}}
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			r.a.Incoming(taken, nil)
			r.shows("Send 2 files")
			r.sees("a.png and b.png, 2 KB")
			r.walk("flaky-tests", "Send to flaky-tests")
			r.asked("give devbox w3  a.png b.png")
			r.never("drop")
			r.a.Incoming(taken, nil)
			r.shows("Send 2 files")
			r.back()
			r.hides("Send 2 files")
			r.asked("drop a.png b.png")
		})
	}
}

func TestIncomingFilesToAnotherFolder(t *testing.T) {
	r := open(t, aPhone)
	r.a.Incoming([]files.Taken{{Name: "a.png", Path: "/app/out/a.png", Size: 1000}}, nil)
	r.shows("Another folder")
	r.Scroll(ui.Point{X: 200, Y: 600}, 0, 900)
	r.walk("Another folder", "laptop", "Downloads", "Put it in Downloads")
	r.asked("put laptop /home/me/Downloads a.png")
	r.never("drop")
}

// TestDocumentLeadsToItsFiles: a link of a document to a file opens the file,
// and its pictures come from the machine.
func TestDocumentLeadsToItsFiles(t *testing.T) {
	r := open(t, aPhone)
	r.f.Views["/home/me/src/web/README.md"] = files.View{Kind: "text", Text: "Look at the [sign-in](internal/auth/token.go).\n\n![Its page](login-screen.png)\n"}
	r.walk("More", "Files", "web", "README.md")
	r.asked("view devbox /home/me/src/web/login-screen.png")
	at, ok := r.AccessByRole(ui.RoleLink, "sign-in")
	if !ok {
		t.Fatal("no link")
	}
	r.ClickAt(at.Bounds.Center())
	r.asked("view devbox /home/me/src/web/internal/auth/token.go")
}

func TestIncomingText(t *testing.T) {
	r := open(t, aPhone)
	r.a.IncomingText("https://example.com/issue/4")
	r.shows("https://example.com/issue/4")
	r.hides("Another folder")
	r.walk("Send to auth-refresh")
	r.until("the message", func() bool { return r.queued() == 1 })
}

// TestSharedTextGoesOnce: the reply to a shared text is lost. The app keeps the
// agent and the instructions, and asks again under the same name, so that the
// machine takes the text one time.
func TestSharedTextGoesOnce(t *testing.T) {
	got := make(chan dc.QueuedPrompt, 9)
	r := open(t, aPhone, func(b *phonetest.Backend) {
		b.OnQueue = func(_ string, q dc.QueuedPrompt) (string, error) {
			got <- q
			if err := q.Sending("run1"); err != nil || len(got) > 1 {
				return "q1", err
			}
			return "", errors.New("connection reset")
		}
	})
	r.a.IncomingText("shared words")
	r.shows("shared words")
	r.walk("flaky-tests")
	r.write("Say what to do with it", "Fix this")
	r.walk("Send to flaky-tests")
	r.until("the first try", func() bool { return len(got) == 1 })
	r.settle()
	r.a.Now = func() time.Time { return phonetest.Now.Add(time.Minute) }
	r.until("the second try", func() bool { r.a.Redraw(); return len(got) == 2 })
	r.hides("Say what to do with it")
	x, y := <-got, <-got
	if x.ID == "" || x.ID != y.ID || x.Window != y.Window || y.Instance != "run1" || y.Text != "Fix this\nshared words" {
		t.Errorf("sent %+v and then %+v", x, y)
	}
}

// TestTooLongTextStays: a text that no queue takes leaves the sheet open.
func TestTooLongTextStays(t *testing.T) {
	r := open(t, aPhone)
	r.a.IncomingText(strings.Repeat("words ", 4000))
	r.until("the sheet", func() bool { return r.named("Send to auth-refresh") })
	r.settle()
	r.walk("Send to auth-refresh")
	r.shows("The message is too long. Shorten it and try again.")
	if r.queued() != 0 || !r.named("Send to auth-refresh") {
		t.Errorf("the text is gone: %q", r.Texts())
	}
}

// TestCopyToAMachineCanBeUndone: Undo stops a copy that still moves, and puts a
// finished one in the trash of its machine.
func TestCopyToAMachineCanBeUndone(t *testing.T) {
	for _, done := range []bool{false, true} {
		r := open(t, aTablet)
		r.walk("More", "Files", "web", "README.md", "Send to an agent", "Downloads on laptop")
		r.asked("between devbox /home/me/src/web/README.md laptop ")
		r.shows("Copying README.md to Downloads on laptop.")
		want := "cancel " + r.f.Copies()[0].ID
		if done {
			c := r.f.Copies()[0]
			c.State, c.Final = "done", "/home/me/Downloads/README.md"
			r.f.Set([]files.Copy{c})
			want = "trash laptop /home/me/Downloads/README.md"
		}
		r.walk("Undo")
		r.asked(want)
		r.shows("Undone.")
	}
}

// TestRemovedFileShowsItsLines: a touch on a removed file shows what it had.
func TestRemovedFileShowsItsLines(t *testing.T) {
	for _, d := range devices {
		r := open(t, d)
		r.walk("More", "Files", "web", "Changed", "legacy.go")
		r.shows("This file is removed. These are the lines that it had in the last commit.")
		r.sees("Line 1")
	}
}

// TestCopiesComeAfterTheQuestions: an agent waits, a copy does not.
func TestCopiesComeAfterTheQuestions(t *testing.T) {
	r := open(t, aPhone)
	r.f.Set(phonetest.Copying())
	r.shows("2 copies need you")
	texts := r.Texts()
	if card, last := slices.Index(texts, "2 copies need you"), slices.Index(texts, "flaky-tests"); card < last {
		t.Errorf("the copies are above a question: %q", texts)
	}
}

// TestProjectLeadsToItsFolder: Files in the menu of a project and its row in
// Files open the folder of the project, also from a daemon that sends only the
// name of the folder. No name goes out as a path.
func TestProjectLeadsToItsFolder(t *testing.T) {
	for _, d := range devices {
		for _, old := range []bool{false, true} {
			t.Run(d.name+", an older daemon: "+strconv.FormatBool(old), func(t *testing.T) {
				age := func(b *phonetest.Backend) {
					for i := range b.Machines {
						for j := range b.Machines[i].State.Sessions {
							if old {
								b.Machines[i].State.Sessions[j].Cwd = ""
							}
						}
					}
				}
				r := projects(t, d, age)
				where := "~/src/web"
				if old {
					where = "web"
				}
				r.tap("Menu of web, devbox · " + where)
				r.tap("Files")
				r.shows("go.mod")
				r = open(t, d, age)
				r.walk("More", "Files", "tuios, ~/dev/tuios")
				r.asked("open laptop /home/me/dev/tuios")
			})
		}
	}
}
