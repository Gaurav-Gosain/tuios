package phone_test

import (
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestFirstFolder(t *testing.T) {
	for _, d := range []device{anIPhone, aTablet} {
		r := open(t, d, func(b *phonetest.Backend) {
			b.AnswerStarts()
			b.On["list-conversations"] = nil
			b.Machines = b.Machines[:1]
			b.Machines[0].State = appui.State{Up: true}
		})
		r.sees("Choose a folder on devbox")
		r.tap("Projects")
		count := 0
		for _, n := range r.AccessAll() {
			if n.Name == "New project" && !n.Offscreen {
				count++
			}
		}
		if count != 1 {
			t.Errorf("Found %d project buttons", count)
		}
		r.tap("Home")
		r.tap("Describe the work")
		r.shows("Choose a folder.")
		r.hides("Another folder")
		r.tap("Choose a folder")
		r.shows("All folders on devbox")
	}
}

func TestFirstFinish(t *testing.T) {
	r := open(t, aTablet, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		m := &b.Machines[0].State
		m.Agents = m.Agents[3:4]
		m.Agents[0].Message = "The login test passed."
		m.Items = nil
		m.Inbox = appui.BuildInbox(m.Agents, nil)
	})
	r.hides("Open an agent to read")
	r.tap("Open conversation")
	r.shows("Conversation menu")
}

func TestNewKeyboardStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, key := range []ui.Modifiers{ui.Cmd, ui.Ctrl} {
			r := openNew(t, aTablet)
			r.shows("web")
			r.shows("62% left. Full again at 18:00.")
			r.tap(newField)
			r.Type("Check the tests")
			r.Resize(512, 768)
			r.settle()
			r.Key(key, ui.KeyEnter)
			synctest.Wait()
			r.until("start", func() bool { return r.did("start-agent") })
			r.settle()
			if len(r.called("start-agent")) != 1 {
				t.Fatal("A single key started multiple agents")
			}
		}
	})
}

func TestFirstNotice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const prompt = "Check the login test."
		for _, d := range []device{anIPhone, aTablet} {
			r := openNew(t, d, func(b *phonetest.Backend) {
				b.Talks["w20"] = appui.Page{Entries: []appui.Entry{{ID: "first", Role: "user", Kind: "text", Text: prompt}}, Cursor: "c1"}
			})
			r.shows("web")
			r.shows("62% left. Full again at 18:00.")
			r.write(newField, prompt)
			r.tap("Start")
			synctest.Wait()
			r.shows("Undo")
			r.shows(prompt)
			message, ok := r.Find(prompt)
			undo := r.box("Undo")
			if !ok || message.Y+message.H+8 > undo.Y {
				t.Errorf("Message at %v, Undo at %v", message, undo)
			}
			if d == aTablet {
				r.typing(306)
				undo = r.box("Undo")
				if undo.X+undo.W > message.X || undo.Y+undo.H > d.h-306 {
					t.Errorf("Undo at %v covers the conversation or keyboard", undo)
				}
			}
		}
	})
}

func TestNewSplitDestination(t *testing.T) {
	r := openNew(t, aTablet, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		b.Machines[0].State = appui.State{Up: true}
	})
	r.shows("web")
	r.typing(306)
	for _, w := range []float32{1024, 512, 341, 1024} {
		r.Resize(w, 768)
		r.settle()
		if w >= 512 {
			r.sees("web · devbox")
		} else {
			r.hides("web · devbox")
		}
		r.over(462, "Start", "Folder: web on devbox", newField)
	}
}

func TestFirstQuestionSummary(t *testing.T) {
	r := open(t, aTablet, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		m := &b.Machines[0].State
		m.Items = m.Items[:1]
		m.Agents = m.Agents[:1]
		m.Inbox = appui.BuildInbox(m.Agents, m.Items)
	})
	r.sees("1 needs you")
	r.hides("0 at work")
	r.hides("0\u00a0at\u00a0work")
	r.tap("Show agents")
	r.sees("Needs you")
}
