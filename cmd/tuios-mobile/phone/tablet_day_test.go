package phone_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func oldTasks(b *phonetest.Backend) {
	b.AnswerTasks()
	b.Machines = b.Machines[:1]
	old := phonetest.Ago(35 * 24 * time.Hour)
	tasks := []dc.Task{{ID: "blocked", Session: "web", Stage: dc.StageDoing, StageAt: old, Title: "Choose a domain", Blocked: &dc.TaskBlock{Reason: "Check with operations", At: old}}}
	for i := range 17 {
		at := old
		if i == 0 {
			at = phonetest.Ago(time.Hour)
		}
		tasks = append(tasks, dc.Task{ID: strconv.Itoa(i), Session: "web", Stage: dc.StageDoing, StageAt: at, Title: fmt.Sprintf("Update site %02d", i)})
	}
	b.Tasks["devbox"] = tasks
}

func TestProjectsCountsOnlyQuestions(t *testing.T) {
	r := open(t, landscapeTablet, oldTasks)
	st := &r.b.Machines[0].State
	first := st.Items[0]
	set := func(items ...dc.AttentionItem) {
		r.b.Change(func() { st.Items = items; st.Inbox = appui.BuildInbox(st.Agents, items) })
		r.a.Redraw()
		r.settle()
	}
	r.a.SetHome("projects")
	set(dc.AttentionItem{ID: "letter", Kind: dc.AttentionMail, Session: "web", Window: "w1"})
	if r.named("1 needs you") || r.named("2 need you") {
		t.Errorf("mail or status counted as an answer: %q", r.Texts())
	}
	set(first)
	if !r.named("1 needs you") {
		t.Fatalf("wrong count: %q", r.Texts())
	}
	r.tap("1 needs you")
	r.shows("Allow once")
}

func TestOlderBoardCardsStayReachable(t *testing.T) {
	r := theBoard(t, aTablet, oldTasks)
	r.shows("Update site 00")
	r.hides("No agent works on it")
	r.hides("Choose a domain")
	r.hides("Update site 01")
	r.tap("Older cards")
	r.shows("Choose a domain")
	r.shows("Update site 01")
}

func TestCloseNoticeAbovePrompt(t *testing.T) {
	r := terminal(t, landscapeTablet, func(b *phonetest.Backend) { quietPanes(b); ask(b, "close-window", nil) })
	r.tap("Close auth-refresh")
	r.until("open again", func() bool { return r.named("Open again") })
	if box := r.box("Open again"); box.Y+box.H > landscapeTablet.top+72 {
		t.Fatalf("action over terminal: %v", box)
	}
}

func TestShellAtRestCheckedAgain(t *testing.T) {
	var tries atomic.Int32
	r := terminal(t, landscapeTablet, func(b *phonetest.Backend) {
		quietPanes(b)
		b.Panes[1].Foreground = ""
		ask(b, "close-window", nil)
		b.On["close-window"] = func(_ string, p map[string]any) (any, error) {
			if x, ok := p["expect"].(dc.Expect); !ok || !x.AtRest {
				t.Error("lost the check for a running program")
			}
			if tries.Add(1) == 1 {
				return nil, &dc.VerbCallError{Code: dc.ErrVerbConditionFailed, Hint: &dc.VerbHint{Param: "expect.at_rest"}}
			}
			return map[string]any{}, nil
		}
	})
	r.tap("Close shell")
	r.until("close after ls", func() bool { return r.named("Open again") || r.HasText("shell changed just now. Close it?") })
	if tries.Load() != 2 || !r.named("Open again") {
		t.Errorf("close at shell prompt: %q", r.Texts())
	}
}

type slowPictures struct {
	phone.Files
	load  chan struct{}
	ready atomic.Bool
}

func (f *slowPictures) View(machine, file string, page, maxPx int) (files.View, error) {
	if strings.HasSuffix(file, ".png") {
		f.ready.Store(true)
		<-f.load
	}
	return f.Files.View(machine, file, page, maxPx)
}
func (f *slowPictures) Bytes(ctx context.Context, machine, file string, limit int64) ([]byte, error) {
	select {
	case <-f.load:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return f.Files.Bytes(ctx, machine, file, limit)
}

func TestSmallPictureTakesOneRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := open(t, landscapeTablet)
		for dir, entries := range r.f.Tree {
			for i, e := range entries {
				if e.Name == "login-screen.png" {
					r.f.Tree[dir][i].Size = int64(len(r.f.Views[e.Path].Image))
				}
			}
		}
		r.walk("More", "Files", "web", "login-screen.png")
		r.until("picture", func() bool {
			synctest.Wait()
			for _, v := range r.AccessAll() {
				if v.Name == "login-screen.png" && v.Bounds.H > 80 {
					return true
				}
			}
			return false
		})
		r.never("view")
	})
}

func TestKeepFileUntilPictureArrives(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := open(t, landscapeTablet)
		f := &slowPictures{Files: r.f, load: make(chan struct{})}
		r.a.Hooks.Files = f
		r.walk("More", "Files", "web", "README.md")
		r.shows("The site and its sign-in.")
		r.tap("login-screen.png")
		r.until("read picture", f.ready.Load)
		r.settle()
		kept := r.HasText("The site and its sign-in.")
		close(f.load)
		r.until("picture arrived", func() bool {
			synctest.Wait()
			return !r.HasText("The site and its sign-in.") && !r.HasText("Reading login-screen.png")
		})
		if !kept {
			t.Error("the document disappeared before the picture arrived")
		}
	})
}

func TestTerminalFollowsKeyboard(t *testing.T) {
	r := tabletTerminals(t)
	d := landscapeTablet
	r.SetInsets(d.top, 0, 310, 0)
	r.settle()
	r.SetInsets(d.top, 0, d.bottom, 0)
	for i := range 20 {
		r.pass(time.Second / 60)
		pane := r.box("Terminal build")
		if !r.named("Keyboard") && d.h-d.bottom-pane.Y-pane.H > 10 {
			t.Fatalf("frame %d leaves %v below pane", i, d.h-d.bottom-pane.Y-pane.H)
		}
	}
}

func busyHistory(b *phonetest.Backend) {
	var entries []appui.Entry
	for i := range 42 {
		entries = append(entries, appui.Entry{Role: "assistant", Kind: "text", Text: fmt.Sprintf("Line %02d of the work log. The next check is ready.", i), ID: fmt.Sprint(i), At: phonetest.Now.UnixMilli()})
	}
	b.Talks["w4"] = appui.Page{Entries: entries, Cursor: "c1"}
	st := &b.Machines[0].State
	st.Items = nil
	st.Inbox = appui.BuildInbox(st.Agents, nil)
}
func TestLateHelpersKeepTheLastLine(t *testing.T) {
	for _, d := range []device{thePhone, landscapeTablet} {
		r := openBilling(t, d, 1, busyHistory)
		const last = "Line 41 of the work log. The next check is ready."
		r.shows(last)
		before := r.box(last)
		r.b.Change(func() {
			r.b.AddCrew(9)
			st := &r.b.Machines[0].State
			st.Items = nil
			st.Inbox = appui.BuildInbox(st.Agents, nil)
		})
		r.a.Redraw()
		r.settle()
		after := r.box(last)
		if before.Y != after.Y {
			t.Errorf("%s: the last line moved from %v to %v", d.name, before, after)
		}
	}
}

func TestMachinePageSpace(t *testing.T) {
	r := open(t, landscapeTablet, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		b.Machines[0].Rights = allows("list", "write", "files")
	})
	r.tap("More")
	if a, b := r.starts("Board,").Bounds, r.starts("Files,").Bounds; b.Y < a.Y+a.H {
		t.Fatalf("stacked shortcuts overlap: %v %v", a, b)
	}
	r.tap("Settings")
	if r.starts("Fit terminals").Bounds.X <= r.box("Look").X {
		t.Error("terminal options do not use the second column")
	}
	r.back()
	r.a.OpenMachine("devbox")
	r.settle()
	r.walk("Home folder")
	r.shows("Home folder")
}

func TestTabletDayFileHeader(t *testing.T) {
	r := open(t, landscapeTablet)
	r.walk("More", "Files", "web", "README.md")
	r.shows("The site and its sign-in.")
	path := r.box("~/src/web")
	for _, name := range []string{"Send to an agent", "Save to this device", "Share"} {
		b := r.box(name)
		if b.W < 44 || b.W > 52 || b.H < 44 || b.X < path.X+path.W || path.W < 240 {
			t.Errorf("%s at %v, path at %v", name, b, path)
		}
	}
}

func TestProjectsCountsQuestionsThisDeviceCanAnswer(t *testing.T) {
	r := open(t, landscapeTablet, func(b *phonetest.Backend) {
		oldTasks(b)
		m := &b.Machines[0]
		m.State.Items = m.State.Items[:1]
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
		m.Rights = allows("list", "write")
	})
	r.a.SetHome("projects")
	r.settle()
	if r.named("1 needs you") {
		t.Error("the machine does not allow this device to answer")
	}
	r.b.Change(func() {
		m := &r.b.Machines[0]
		m.Rights = allows("list", "respond")
		m.State.Opened++
	})
	r.a.Redraw()
	r.settle()
	if r.named("1 needs you") {
		t.Error("the old question still counts during reconnection")
	}
	r.b.Change(func() { m := &r.b.Machines[0]; m.State.Read = m.State.Opened })
	r.a.Redraw()
	r.settle()
	r.tap("1 needs you")
	r.shows("Allow once")
}

func TestOlderCardsBringTheirFilters(t *testing.T) {
	r := theBoard(t, landscapeTablet, func(b *phonetest.Backend) {
		oldTasks(b)
		b.Tasks["devbox"][2].Project = "archive"
	})
	r.shows("Update site 00")
	if r.named("archive") {
		t.Error("the project has no visible cards")
	}
	r.tap("Older cards")
	r.tap("archive")
	r.shows("Update site 01")
	r.tap("Older cards")
	r.settle()
	if r.named("archive") || !r.HasText("Update site 00") {
		t.Error("hiding the selected project left the board empty")
	}
}

func TestShellStartsWorkBeforeRetry(t *testing.T) {
	var tries atomic.Int32
	r := terminal(t, landscapeTablet, func(b *phonetest.Backend) {
		quietPanes(b)
		ask(b, "close-window", nil)
		b.On["close-window"] = func(_ string, p map[string]any) (any, error) {
			tries.Add(1)
			b.Change(func() { b.Panes = append([]dc.WindowRow(nil), b.Panes...); b.Panes[1].Foreground = "vim main.go" })
			return nil, &dc.VerbCallError{Code: dc.ErrVerbConditionFailed, Hint: &dc.VerbHint{Param: "expect.at_rest"}}
		}
	})
	r.tap("Close shell")
	r.until("protect running program", func() bool { return r.HasText("vim still runs here. Close it?") })
	r.tap("Cancel")
	if tries.Load() != 1 || r.named("Open again") {
		t.Fatal("the app retried closing a busy shell")
	}
}
