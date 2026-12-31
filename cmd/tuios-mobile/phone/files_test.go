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
	"github.com/Gaurav-Gosain/tuios/internal/appui"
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

// TestFolderThatTakesNoFiles offers another folder when the person tries to send.
func TestFolderThatTakesNoFiles(t *testing.T) {
	r := open(t, aPhone)
	r.f.Access["devbox"] = files.Access{Files: true, Roots: []string{"/home/me/Downloads"}}
	r.walk("More", "Files", "web")
	r.shows("README.md")
	r.hides("This folder takes no files from this device.")
	r.hides("Send files here")
	r.walk("More for README.md")
	r.hides("Rename")
	r.hides("Move to the trash")
	r.back()
	r.walk("More for web", "Send files here")
	r.shows("This folder takes no files from this device.")
	r.walk("Open ~/Downloads")
	r.asked("open devbox /home/me/Downloads")
}

// TestAFolderThatIsNotThere: a machine names the folder that takes files from its
// home folder, and the folder can be missing. The page says it, and does not show
// the home folder in its place.
func TestAFolderThatIsNotThere(t *testing.T) {
	r := open(t, aPhone)
	r.f.Access["devbox"] = files.Access{Files: true, Roots: []string{"~/Downloads/tuios"}}
	r.f.Gone = []string{"/home/me/Downloads/tuios"}
	r.walk("More", "Files", "web")
	r.shows("README.md")
	r.walk("More for web", "Send files here", "Open ~/Downloads/tuios")
	r.shows("This folder is not on devbox. Make it there, or open another folder.")
	r.asked("receive devbox")
	r.asked("open devbox /home/me/Downloads/tuios")
	r.sees("tuios")
}

// TestLongFoldersLookDifferent: a path that is too long loses its start, so the
// folder at its end shows.
func TestLongFoldersLookDifferent(t *testing.T) {
	const long = "/var/folders/w6/hzb0jzqd647bzm2v_kg5k6k8000gn/T/a-walk-through-the-app-1235467/projects-of-the-walk/"
	r := open(t, aPhone, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		for i, name := range []string{"web", "api"} {
			b.Machines[0].State.Sessions[i].Cwd = long + name
		}
	})
	r.walk("More", "Files")
	img := r.Image()
	k := float32(img.Rect.Dx()) / aPhone.w
	row := func(name string) []uint8 {
		box, ok := r.Find(long + name)
		if !ok {
			t.Fatalf("no line of %s: %q", name, r.Texts())
		}
		var out []uint8
		for y := range int(box.H * k) {
			for x := range int(box.W * k) {
				out = append(out, img.RGBAAt(int(box.X*k)+x, int(box.Y*k+0.5)+y).R)
			}
		}
		return out
	}
	if slices.Equal(row("web"), row("api")) {
		t.Error("two folders have the same line")
	}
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

// TestFilesStayForTheirAgent: another agent took the terminal while the files
// went to the machine. It gets no message until the person says so.
func TestFilesStayForTheirAgent(t *testing.T) {
	r := open(t, aPhone)
	r.b.Change(func() {
		for i := range r.b.Machines[0].State.Agents {
			if ag := &r.b.Machines[0].State.Agents[i]; ag.Session == "web" && ag.Window == "w1" {
				ag.Harness = "codex"
			}
		}
	})
	r.f.Set([]files.Copy{given("done")})
	r.settle()
	r.walk("More", "Transfers")
	r.shows("auth-refresh is no longer in this terminal.")
	if n := r.queued(); n != 0 {
		t.Fatalf("%d messages went to another agent", n)
	}
	r.walk("Send anyway")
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

func TestTransfersCountBatchesByState(t *testing.T) {
	r := open(t, aPhone)
	list := phonetest.Copying()
	r.f.Set(list)
	r.walk("More", "Transfers")
	r.shows("1 moving, 1 waiting, 2 need you")
	r.sees("Waiting for laptop\n5.4 of 9 MB")
	list = slices.Clone(list)
	list[1].State = "running"
	list[2].State = "queued"
	r.f.Set(list)
	r.shows("2 moving, 2 need you")
	r.hides("Waiting")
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
	r.shows("Send. Choose an agent first.")
	r.walk("auth-refresh", "Send to auth-refresh")
	r.until("the message", func() bool { return r.queued() == 1 })
}

func addPanes(b *phonetest.Backend, m int, agents ...dc.Agent) {
	b.Machines[m].State.Agents = append(agents, b.Machines[m].State.Agents...)
	b.Machines[m].State.Inbox = appui.BuildInbox(b.Machines[m].State.Agents, b.Machines[m].State.Items)
}

// TestAShellGetsNoFile: only agents can get a file, and one that works or waits
// is the first choice.
func TestAShellGetsNoFile(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		addPanes(b, 0, dc.Agent{Window: "s1", Session: "web", Name: "dev server", State: "none"}, dc.Agent{Window: "s2", Session: "web", State: "none"},
			dc.Agent{Window: "w8", Session: "web", Name: "old-work", Harness: "codex", State: dc.AgentIdle})
	})
	r.walk("More", "Files", "web", "README.md", "Send to an agent")
	r.shows("Send to auth-refresh")
	r.walk("Show all agents")
	r.shows("old-work")
	r.hides("dev server")
}

// TestAFileWithoutAnAgent: with only shells the sheet says that no agent runs,
// and leads to New with the path of the file.
func TestAFileWithoutAnAgent(t *testing.T) {
	r := open(t, aPhone, (*phonetest.Backend).AnswerStarts, func(b *phonetest.Backend) {
		for i := range b.Machines {
			b.Machines[i].State = appui.State{Sessions: b.Machines[i].State.Sessions, Up: true, Agents: []dc.Agent{{Window: "s1", Session: "web", Name: "dev server", State: "none"}}}
		}
	})
	r.walk("More", "Files", "web", "README.md", "Send to an agent")
	r.shows("No agent runs now.")
	r.hides("dev server")
	r.walk("New agent")
	r.until("the path in the text", func() bool {
		n, ok := r.AccessByRole(ui.RoleTextField, newField)
		return ok && strings.Contains(n.Value, "/home/me/src/web/README.md")
	})
	r.shows("devbox · ~/src/web")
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
	r.shows("Send. Choose an agent first.")
	r.settle()
	r.walk("auth-refresh", "Send to auth-refresh")
	r.shows("The message is too long. Shorten it and try again.")
	if r.queued() != 0 || !r.named("Send to auth-refresh") {
		t.Errorf("the text is gone: %q", r.Texts())
	}
}

// TestCopyToAMachineCanBeCancelled: Cancel stops a copy that still moves. A
// complete one stays, also when the machine had the same file before the copy or
// left the old one.
func TestCopyToAMachineCanBeCancelled(t *testing.T) {
	const there = "/home/me/Downloads/README.md"
	for name, end := range map[string]func(*files.Copy){
		"moves":   nil,
		"new":     func(c *files.Copy) { c.Final = there },
		"same":    func(c *files.Copy) { c.Final, c.Same = there, 1 },
		"skipped": func(c *files.Copy) { c.Target = there },
	} {
		r := open(t, aTablet)
		r.walk("More", "Files", "web", "README.md", "Send to an agent", "Downloads on laptop")
		r.asked("between devbox /home/me/src/web/README.md laptop ")
		r.shows("Copying README.md to Downloads on laptop.")
		c := r.f.Copies()[0]
		if end == nil {
			r.walk("Cancel")
			r.asked("cancel " + c.ID)
			r.shows("The copy is cancelled.")
			continue
		}
		c.State = "done"
		end(&c)
		r.f.Set([]files.Copy{c})
		r.walk("Cancel")
		r.shows("The copy was complete. README.md stays on laptop.")
		t.Log(name)
		r.never("trash")
	}
}

// TestRemovedFileShowsItsLines: a touch on a removed file shows what it had.
func TestRemovedFileShowsItsLines(t *testing.T) {
	for _, d := range devices {
		r := open(t, d)
		r.walk("More", "Files", "web", "Changed", "legacy.go")
		r.shows("This file is removed. These are the lines that it had in the last commit.")
		r.sees("Removed lines 1 to 6")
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

func TestFileControlsLeaveRoomForTheLastRow(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		r := open(t, aPhone)
		r.walk("More", "Files", "web")
		r.SetPreferences(ui.Preferences{TextScale: scale})
		r.f.Set(phonetest.Copying()[:1])
		r.a.FilesChanged()
		r.until("transfer", func() bool { return r.HasText("trace.zip") })
		r.Scroll(ui.Point{X: 180, Y: 400}, 0, 4000)
		r.settle()
		last, ok := r.AccessNamed("More for release-notes-for-the-sign-in-with-many-more-words.txt")
		card, seen := r.Find("trace.zip")
		if !ok || !seen || last.Bounds.H < 44 || last.Bounds.Y+last.Bounds.H > card.Y {
			t.Errorf("text at %g, last file at %v and transfer at %v", scale, last.Bounds, card)
		}
	}
}

func TestFileDestinationClearsTheSafeArea(t *testing.T) {
	r := open(t, aPhone)
	r.walk("More", "Files", "web", "README.md", "Send to an agent")
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	for range 3 {
		r.Scroll(ui.Point{X: 180, Y: 480}, 0, 2400)
		r.settle()
	}
	last, ok := r.AccessNamed("Another folder")
	if !ok || last.Bounds.H < 44 || last.Bounds.Y+last.Bounds.H > aPhone.h-aPhone.bottom {
		t.Errorf("last folder at %v", last.Bounds)
	}
}

func TestFileActionsFitWithLargeText(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone, {"fold", 673, 841, 59, 0, 34, 0}} {
		r := open(t, d)
		r.walk("More", "Files", "web", "Changed", "token.go")
		r.SetPreferences(ui.Preferences{TextScale: 2})
		r.settle()
		for _, inset := range []float32{d.bottom, 336} {
			r.SetInsets(d.top, d.right, inset, d.left)
			r.settle()
			for _, label := range []string{"Send to an agent", "Save to this device", "Share"} {
				n, ok := r.AccessNamed(label)
				b := n.UnclippedBounds
				if !ok || b.W < 44 || b.H < 44 || b.Y < d.top || b.Y+b.H > d.h-inset || b.X < 0 || b.X+b.W > d.w {
					t.Errorf("%s, inset %v, %s at %v", d.name, inset, label, b)
				}
			}
		}
	}
}

func TestFileMenuReturnsToThePreview(t *testing.T) {
	r := open(t, aTablet)
	r.walk("More", "Files", "web", "README.md")
	check := func() {
		t.Helper()
		chosen, ok := r.AccessNamed("README.md, 6 KB, yesterday")
		other, found := r.AccessNamed("docs, yesterday")
		if !ok || !found || !chosen.Selected || other.Selected {
			t.Errorf("README.md selected %v. Folder selected %v.", chosen.Selected, other.Selected)
		}
	}
	check()
	r.walk("More for docs")
	r.shows("Open")
	r.back()
	check()
}

// TestLongFileReload checks the whole text before and after a change at the end.
func TestLongFileReload(t *testing.T) {
	const path = "/home/me/src/web/go.mod"
	r := open(t, anIPhone)
	lines := strings.Repeat("example.com/ui v1.2.3\n", 4999)
	set := func(end string, mtime int64) {
		text := lines + end
		r.f.Views[path] = files.View{Kind: "text", Text: text, Size: int64(len(text)), MTime: mtime}
	}
	set("v1", 23)
	r.walk("More", "Files", "web", "go.mod")
	check := func(end string) {
		t.Helper()
		r.until("last line "+end, func() bool {
			field, ok := r.AccessByRole(ui.RoleTextField, "go.mod")
			return ok && field.Bounds.H > 130 && field.Value == lines+end
		})
	}
	check("v1")
	set("v12", 3)
	r.walk("More for go.mod", "Read it again")
	check("v12")
}

func TestFailedTransferWords(t *testing.T) {
	for _, d := range []device{aPhone, landscapeTablet} {
		r := open(t, d)
		task := given("failed")
		task.For, task.Group = files.ToFolder, ""
		task.Error, task.Code = "Verb file-stat has no parameter hold", session.ErrVerbInvalidParams
		r.f.Set([]files.Copy{task})
		r.walk("More", "Transfers")
		r.sees("Update tuios and try again.")
		r.hides("file-stat")
		r.hides("parameter")
		r.shows("Try again")
	}
}
