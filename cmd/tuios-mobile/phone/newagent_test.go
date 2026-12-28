package phone_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const newField = "What do you need done?"

// shows waits for text, as answers of a machine come on a goroutine.
func (r *rig) shows(text string) {
	r.t.Helper()
	r.until(text+" shows", func() bool { return r.HasText(text) })
	r.settle()
}

func (r *rig) write(field, text string) {
	r.t.Helper()
	if err := r.Focus(field); err != nil {
		r.t.Fatal(err)
	}
	r.Type(text)
	r.settle()
}

func openNew(t *testing.T, d device, prep ...func(*phonetest.Backend)) *rig {
	r := open(t, d, append([]func(*phonetest.Backend){(*phonetest.Backend).AnswerStarts}, prep...)...)
	r.tap("New")
	return r
}

// last is the last call of verb with its params.
type caught struct {
	verb   string
	params map[string]any
}

func catch(b *phonetest.Backend, verb string, into *[]caught) {
	was := b.On[verb]
	b.On[verb] = func(m string, p map[string]any) (any, error) {
		*into = append(*into, caught{verb, p})
		if was == nil {
			return nil, nil
		}
		return was(m, p)
	}
}

// TestNewNeedsOnlyText starts an agent with a text and one touch, and shows its
// conversation with what happened so far.
func TestNewNeedsOnlyText(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			var calls []caught
			r := openNew(t, d, func(b *phonetest.Backend) { catch(b, "start-agent", &calls) })
			r.shows("62% left. Full again at 18:00.")
			r.write(newField, "Limit the login route")
			r.tap("Start")
			r.shows("Gave it your message")
			r.sees("Started Claude")
			r.sees("limit-the-login-route")
			r.hides("New agent")
			if len(calls) != 1 || calls[0].params["agent"] != "claude" || calls[0].params["cwd"] != "/home/me/src/web" || calls[0].params["session"] != "web" {
				t.Errorf("started %+v", calls)
			}
			if !slices.Contains(r.b.Calls(), "queue devbox web w20 Limit the login route") {
				t.Errorf("the message did not go out: %q", r.b.Calls())
			}
			if d.name == aPhone.name {
				r.back()
			}
			r.tap("New")
			r.shows(newField)
		})
	}
}

func TestNewInACopy(t *testing.T) {
	var calls []caught
	r := openNew(t, aPhone, func(b *phonetest.Backend) { catch(b, "new-worktree", &calls) })
	r.shows("web")
	r.write(newField, "Add a dark mode")
	r.sees("The agent changes your files")
	r.tap("Work on a copy")
	r.sees("Your files in web stay as they are")
	r.tap("Start")
	r.shows("Made a copy of web. Merge it when the work is good.")
	if len(calls) != 1 || calls[0].params["repo"] != "/home/me/src/web" || calls[0].params["branch"] != "add-a-dark-mode" {
		t.Errorf("started %+v", calls)
	}
	r.back()
	r.tap("New")
	r.sees("Your files in web stay as they are")
}

func TestNewWithoutGitSaysWhatToDo(t *testing.T) {
	r := openNew(t, aPhone, func(b *phonetest.Backend) {
		b.On["new-worktree"] = func(string, map[string]any) (any, error) {
			return nil, &dc.VerbCallError{Code: "invalid", Message: "/home/me/src/web is not in a git repository"}
		}
	})
	r.shows("web")
	r.write(newField, "Add a dark mode")
	r.tap("Work on a copy")
	r.tap("Start")
	r.shows("web is not a Git project, so there is no copy of it. Turn off Work on a copy.")
	r.sees("New agent")
	r.sees("Add a dark mode")
}

func TestUndoOfANewAgentGivesTheTextBack(t *testing.T) {
	r := openNew(t, aPhone)
	r.shows("web")
	r.write(newField, "Limit the login route")
	r.tap("Start")
	r.shows("Started limit-the-login-route")
	r.tap("Undo")
	r.shows("Undone.")
	r.sees("2 need you")
	if !slices.Contains(r.b.Calls(), "close-window devbox") {
		t.Errorf("the agent still runs: %q", r.b.Calls())
	}
	r.tap("New")
	r.sees("Limit the login route")
}

func TestUndoGivesThePicturesBack(t *testing.T) {
	r := openWith(t, aPhone, phone.Hooks{Pick: func(int) ([][]byte, error) { return [][]byte{{1}, {2}}, nil }}, (*phonetest.Backend).AnswerStarts)
	r.tap("New")
	r.shows("web")
	r.write(newField, "Build this page")
	r.tap("Add pictures or files")
	r.tap("Photos")
	pictures := func() (n int) {
		for _, i := range r.AccessAll() {
			if i.Name == "Remove the picture" {
				n++
			}
		}
		return n
	}
	r.until("the pictures show", func() bool { return pictures() == 2 })
	r.tap("Start")
	r.shows("Started build-this-page")
	r.tap("Undo")
	r.shows("Undone.")
	r.tap("New")
	r.sees("Build this page")
	if n := pictures(); n != 2 {
		t.Errorf("%d pictures came back, want 2", n)
	}
}

func TestNewKeepsTheTextWhenItCloses(t *testing.T) {
	r := openNew(t, aPhone)
	r.write(newField, "Limit the login route")
	r.tap("Close")
	r.tap("New")
	r.sees("Limit the login route")
}

func TestNewSurvivesARestart(t *testing.T) {
	kept := map[string][]byte{}
	b := phonetest.New()
	b.AnswerStarts()
	hooks := phone.Hooks{Kept: func(n string) []byte { return kept[n] }}
	kept["new"] = []byte(`{"Text":"Limit the login route","Machine":"laptop","By":{"laptop":{"Harness":"codex","Folder":"/home/me/dev/tuios","Copy":true}}}`)
	a := phone.New(b, hooks, phone.Settings{})
	a.Now = func() time.Time { return phonetest.Now }
	tt := ui.NewTesterWith(a.View, aPhone.w, aPhone.h, ui.TesterOptions{})
	defer tt.Close()
	r := &rig{Tester: tt, t: t, a: a, b: b}
	r.settle()
	r.tap("New")
	r.shows("9% left. Full again on Friday.")
	r.sees("Limit the login route")
	r.sees("Your files in tuios stay as they are")
}

// TestALongPressOnNewOffersTheLastStarts: three starts that differ, the newest
// first, and a touch opens New with that agent and that folder.
func TestALongPressOnNewOffersTheLastStarts(t *testing.T) {
	const initial = `{"Machine":"devbox","By":{},"Last":[
		{"Machine":"devbox","Harness":"codex","Folder":"/srv/shop","Copy":true},
		{"Machine":"devbox","Harness":"claude","Folder":"/home/me/src/api"},
		{"Machine":"gone","Harness":"claude","Folder":"/home/me/src/web"}]}`
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			b := phonetest.New()
			b.AnswerStarts()
			h := kept()
			if err := h.Keep("new", []byte(initial)); err != nil {
				t.Fatal(err)
			}
			a := phone.New(b, h, phone.Settings{})
			a.Now = func() time.Time { return phonetest.Now }
			tt := ui.NewTesterWith(a.View, d.w, d.h, ui.TesterOptions{})
			defer tt.Close()
			r := &rig{Tester: tt, t: t, a: a, b: b}
			r.settle()
			r.hold(mid(r.starts("New").Bounds))
			r.hides(newField)
			r.sees("Codex in a copy of shop")
			r.sees("devbox · /srv/shop")
			r.sees("Claude in api")
			r.hides("Claude in web")
			r.tap("Codex in a copy of shop")
			r.shows("devbox · /srv/shop")
			r.sees("Your files in shop stay as they are")
			r.tap("Close")
			r.hold(mid(r.starts("New").Bounds))
			r.tap("Claude in api")
			r.write(newField, "Sort the orders")
			r.tap("Start")
			r.until("the newest start is first", func() bool {
				var got struct{ Last []struct{ Folder string } }
				_ = json.Unmarshal(h.Kept("new"), &got)
				return len(got.Last) == 3 && got.Last[0].Folder == "/home/me/src/api" && got.Last[1].Folder == "/srv/shop"
			})
		})
	}
}

func TestNewChoosesAgentAndFolder(t *testing.T) {
	r := openNew(t, aPhone)
	r.shows("web")
	r.sees("9%")
	r.sees("Not signed in")
	r.hides("Amp")
	r.tap("Codex, 9% left, full again on Friday")
	r.sees("9% left. Full again on Friday.")
	r.tap("Another folder")
	r.write("Find a folder or a path", "/srv/new")
	r.tap("Use /srv/new")
	r.hides("Find a folder or a path")
	r.sees("devbox · /srv/new")
}

func TestNewTakesAPathInTheHomeFolder(t *testing.T) {
	r := openNew(t, aPhone)
	r.shows("web")
	r.tap("Another folder")
	r.write("Find a folder or a path", "~/work/shop")
	r.tap("Use ~/work/shop")
	r.shows("devbox · ~/work/shop")
	r.hides("Find a folder or a path")
}

func TestNewWithoutAFolder(t *testing.T) {
	var calls []caught
	r := openNew(t, aPhone, func(b *phonetest.Backend) {
		catch(b, "new-session", &calls)
		b.On["list-conversations"] = nil
		b.Machines = b.Machines[:1]
		b.Machines[0].State = appui.State{Up: true, Sessions: []dc.SessionRow{{Name: "main"}}}
	})
	r.shows("Choose a folder.")
	r.tap("Open a terminal instead")
	r.until("the sheet closes", func() bool { return !r.HasText("New agent") })
	if len(calls) != 1 || calls[0].params["name"] != "home" || calls[0].params["cwd"] != nil {
		t.Errorf("opened %+v", calls)
	}
}

func TestNewOffersTheMachineWithAnAgent(t *testing.T) {
	r := openNew(t, aPhone, func(b *phonetest.Backend) {
		has := b.On["agent-readiness"]
		b.On["agent-readiness"] = func(m string, p map[string]any) (any, error) {
			if m == "devbox" {
				return map[string]any{}, nil
			}
			return has(m, p)
		}
	})
	r.shows("No agent program is installed on devbox.")
	r.sees("No agent")
	r.shows("Use laptop")
	r.tap("Use laptop")
	r.shows("62% left. Full again at 18:00.")
}

func TestNewLooksIntoFolders(t *testing.T) {
	r := openNew(t, aPhone)
	r.shows("web")
	r.tap("Another folder")
	r.tap("All folders on devbox")
	r.shows("Documents")
	r.hides("todo.txt")
	r.tap("src")
	r.read()
	r.tap("Folder above")
	r.shows("Downloads")
	r.tap("src")
	r.read()
	r.tap("Use src")
	r.hides("Use src")
	r.sees("devbox · ~/src")
	r.back()
	r.until("the sheet closes", func() bool { return !r.HasText("New agent") })
}

// read waits until a folder is there.
func (r *rig) read() {
	r.t.Helper()
	r.until("the folder is there", func() bool { return !r.HasText("Reading the folder") })
	r.settle()
}

// TestNewTakesAFolderThatStillLoads: the person knows the folder, so its button
// and the way up do not wait for the list.
func TestNewTakesAFolderThatStillLoads(t *testing.T) {
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	r := openNew(t, aPhone, func(b *phonetest.Backend) {
		list := b.On["file-list"]
		b.On["file-list"] = func(m string, p map[string]any) (any, error) {
			if dir, _ := p["dir"].(string); strings.HasSuffix(dir, "/src") {
				<-never
			}
			return list(m, p)
		}
	})
	r.shows("web")
	r.tap("Another folder")
	r.tap("All folders on devbox")
	r.shows("Documents")
	r.tap("src")
	r.sees("Reading the folder")
	r.tap("Folder above")
	r.shows("Downloads")
	r.tap("src")
	r.tap("Use src")
	r.hides("Use src")
	r.sees("devbox · ~/src")
}

func TestNewSaysWhatIsNotAllowed(t *testing.T) {
	r := openNew(t, aPhone, func(b *phonetest.Backend) {
		b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false}, Table: "[hosts.my-phone]"}
	})
	r.shows("devbox does not let this device start programs.")
	r.write(newField, "Limit the login route")
	if err := r.Click("Start"); err == nil {
		r.settle()
	}
	if slices.ContainsFunc(r.b.Calls(), func(c string) bool { return strings.HasPrefix(c, "start-agent") }) {
		t.Error("started without the right")
	}
	r.tap("How to allow")
	r.sees("allow = [..., \"open\"]")
	r.back()
	r.sees("New agent")
	r.tap("tuios, laptop · ~/dev/tuios")
	r.hides("devbox does not let this device start programs.")
}

func TestNewNamesTheChoiceOfAgentWithoutTheList(t *testing.T) {
	r := openNew(t, aPhone, func(b *phonetest.Backend) {
		b.On["agent-readiness"] = func(string, map[string]any) (any, error) {
			return nil, &dc.VerbCallError{Code: "forbidden", Message: "no", Hint: &dc.VerbHint{Missing: []string{"open"}, Table: "[hosts.my-phone]"}}
		}
	})
	r.shows("devbox does not let this device")
	r.typing(336)
	r.shows("Choose an agent")
	r.hides("Agent: ")
}

func TestNewStaysAfterAFailedStart(t *testing.T) {
	r := openNew(t, aPhone, func(b *phonetest.Backend) {
		b.On["start-agent"] = func(string, map[string]any) (any, error) { return nil, errors.New("No room on the machine.") }
	})
	r.shows("web")
	r.write(newField, "Limit the login route")
	r.tap("Start")
	r.shows("No room on the machine.")
	r.sees("Limit the login route")
	r.sees("Start")
}

func TestNewWithoutAMachine(t *testing.T) {
	r := openNew(t, aPhone, func(b *phonetest.Backend) {
		for i := range b.Machines {
			b.Machines[i] = phonetest.Down(b.Machines[i])
		}
	})
	r.sees("No machine answers now. Start one, then try again. Your text stays here.")
	r.write(newField, "Limit the login route")
	r.sees("Limit the login route")
	r.tap("Try again")
	if !slices.Contains(r.b.Calls(), "retry devbox") {
		t.Errorf("calls %q", r.b.Calls())
	}
}

// TestNewWhileTheLinkComesBack: a link that drops for a moment does not tell the
// person to start a machine, and the agent keeps its name and its text.
func TestNewWhileTheLinkComesBack(t *testing.T) {
	r := openNew(t, aPhone)
	r.shows("web")
	r.typing(336)
	r.write(newField, "Limit the login route")
	r.sees("Agent: Claude")
	r.tap("Agent: Claude")
	link := func(st dc.TransportState) {
		r.b.Change(func() {
			for i := range r.b.Machines {
				r.b.Machines[i].Status.State = st
			}
		})
		r.a.Redraw()
		r.settle()
	}
	link(dc.TransportConnecting)
	r.sees("tuios is connecting. Your text stays here.")
	r.hides("No machine answers now. Start one, then try again.")
	r.sees("Agent: Claude")
	link(dc.TransportDown)
	r.sees("No machine answers now. Start one, then try again.")
	link(dc.TransportUp)
	r.hides("tuios is connecting. Your text stays here.")
	r.hides("No machine answers now. Start one, then try again.")
	r.sees("Agent: Claude")
}

func TestNewTerminal(t *testing.T) {
	var calls []caught
	r := openNew(t, aPhone, func(b *phonetest.Backend) { catch(b, "new-window", &calls) })
	r.shows("web")
	r.tap("Open a terminal instead")
	r.until("the sheet closes", func() bool { return !r.HasText("New agent") })
	if len(calls) != 1 || calls[0].params["session"] != "web" || calls[0].params["cwd"] != "/home/me/src/web" {
		t.Errorf("opened %+v", calls)
	}
}

// TestHomeStartsWhereItSays: with two machines and no agents, the agent starts
// in the project that Home names, also when that one is not on the first
// machine.
func TestHomeStartsWhereItSays(t *testing.T) {
	var calls []caught
	r := open(t, aPhone, (*phonetest.Backend).AnswerStarts, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:2]
		for i := range b.Machines {
			b.Machines[i].State.Agents, b.Machines[i].State.Items, b.Machines[i].State.Inbox = nil, nil, appui.Inbox{}
		}
		b.Machines[0].State.Sessions[0].LastActive = 5
		b.Machines[1].State.Sessions[0].LastActive = 9
		catch(b, "start-agent", &calls)
	})
	r.sees("tuios is open on laptop. Describe the work, and an agent starts there.")
	r.tap("Describe the work")
	r.write(newField, "Limit the login route")
	r.until("Start is ready", func() bool { n, ok := r.AccessNamed("Start"); return ok && !n.Disabled })
	r.tap("Start")
	r.until("the start", func() bool { return len(calls) > 0 })
	if calls[0].params["cwd"] != "/home/me/dev/tuios" || !slices.Contains(r.b.Calls(), "start-agent laptop") {
		t.Errorf("started %+v: %q", calls, r.b.Calls())
	}
}
