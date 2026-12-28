package phone_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

const homeField = "Describe the work"

func openAsk(t *testing.T, d device, prep ...func(*phonetest.Backend)) *rig {
	r := open(t, d, append([]func(*phonetest.Backend){(*phonetest.Backend).AnswerStarts}, prep...)...)
	r.a.SetHome("ask")
	r.settle()
	r.until("the agents are known", func() bool { _, ok := r.AccessNamed("Agent: Claude"); return ok })
	return r
}

// TestHomeStartsAnAgent: a text and one touch on Home start an agent and show
// its conversation.
func TestHomeStartsAnAgent(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			var calls []caught
			r := openAsk(t, d, func(b *phonetest.Backend) { catch(b, "start-agent", &calls) })
			r.tap("Start")
			if len(calls) != 0 {
				t.Fatal("an empty box started an agent")
			}
			r.write(homeField, "Limit the login route")
			r.tap("Start")
			r.shows("Gave it your message")
			if len(calls) != 1 || calls[0].params["agent"] != "claude" || calls[0].params["cwd"] != "/home/me/src/web" {
				t.Errorf("started %+v", calls)
			}
			if !slices.Contains(r.b.Calls(), "queue devbox web w20 Limit the login route") {
				t.Errorf("the message did not go out: %q", r.b.Calls())
			}
			if d.name == aPhone.name {
				r.back()
			}
			r.hides("Limit the login route")
		})
	}
}

// TestHomeAndNewHaveOneText: the box on Home and the one of New are one draft,
// and a look at another view of Home keeps it.
func TestHomeAndNewHaveOneText(t *testing.T) {
	r := openAsk(t, aPhone)
	r.write(homeField, "Limit the login route")
	r.view("By project")
	r.view("Start work")
	r.sees("Limit the login route")
	r.tap("New")
	r.write(newField, ", and test it")
	r.tap("Close")
	r.sees("Limit the login route, and test it")
}

// TestHomeKeepsItsChoice: New for a project does not change what the person
// picked for the box on Home.
func TestHomeKeepsItsChoice(t *testing.T) {
	r := openAsk(t, aPhone)
	r.tap("Agent: Claude")
	r.tap("Codex, 9% left, full again on Friday")
	r.hides("Agent on devbox")
	r.tap("Folder: web on devbox")
	r.tap("Work on a copy")
	r.write("Find a folder or a path", "/srv/new")
	r.tap("Use /srv/new")
	const folder = "Folder: a copy of new on devbox"
	check := func(when string) {
		t.Helper()
		r.settle()
		if !r.named("Agent: Codex") || !r.named(folder) {
			t.Fatalf("%s: %q", when, r.Texts())
		}
	}
	check("after the choice")
	r.a.NewIn("laptop", "/home/me/dev/tuios")
	r.settle()
	r.tap("Close")
	check("after New for a project")
	r.tap("New")
	r.tap("Close")
	check("after New")
}

// TestHomeStaysWhereThePersonWent: a start that takes long does not pull the
// person out of another page, and keeps what they typed since.
func TestHomeStaysWhereThePersonWent(t *testing.T) {
	gate := make(chan struct{})
	r := openAsk(t, aPhone, func(b *phonetest.Backend) {
		was := b.On["start-agent"]
		b.On["start-agent"] = func(m string, p map[string]any) (any, error) {
			<-gate
			return was(m, p)
		}
	})
	r.write(homeField, "Limit the login route")
	r.tap("Start")
	if !r.named("Starting") {
		t.Error("nothing says that the agent starts")
	}
	r.write(homeField, ". Then the docs")
	r.a.SetTab(phone.TabMore)
	r.settle()
	close(gate)
	r.shows("Started limit-the-login-route")
	r.sees("Settings")
	r.a.SetTab(phone.TabHome)
	r.settle()
	r.sees("Limit the login route. Then the docs")
}

// TestHomeSaysWhatIsNotAllowed: the box says before a touch that this device
// may not start an agent, and how to change that.
func TestHomeSaysWhatIsNotAllowed(t *testing.T) {
	r := open(t, aPhone, (*phonetest.Backend).AnswerStarts, func(b *phonetest.Backend) {
		b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false}, Table: "[hosts.my-phone]"}
	})
	r.a.SetHome("ask")
	r.settle()
	r.shows("devbox does not let this device start programs.")
	if !r.named("How to allow") {
		t.Error("nothing says how to allow it")
	}
	r.write(homeField, "Limit the login route")
	r.tap("Start")
	if slices.ContainsFunc(r.b.Calls(), func(c string) bool { return strings.HasPrefix(c, "queue") }) {
		t.Error("an agent started without the right")
	}
}

// TestHomeKeepsALongFolder: a folder with a long name gets a line of its own with
// the agent, in place of a few letters beside the arrow.
func TestHomeKeepsALongFolder(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := openAsk(t, d)
			r.tap("Folder: web on devbox")
			r.write("Find a folder or a path", "/srv/infra-with-a-long-name")
			r.pick("Use /srv/infra-with-a-long-name")
			folder, start := r.box("Folder: infra-with-a-long-name on devbox"), r.box("Start")
			if folder.W < 130 || folder.Y+folder.H > start.Y+1 && d.w < 500 {
				t.Errorf("the folder is at %v and Start at %v", folder, start)
			}
		})
	}
}

// TestHomeSaysOnceThatNothingAnswers: the title says it, so the box does not.
func TestHomeSaysOnceThatNothingAnswers(t *testing.T) {
	r := openAsk(t, aPhone)
	r.b.Change(func() {
		for i := range r.b.Machines {
			r.b.Machines[i] = phonetest.Down(r.b.Machines[i])
		}
	})
	r.a.Redraw()
	r.shows("No machine answers")
	r.hides("No machine answers now. Start one, then try again.")
}

// TestHomeShowsWholeLines: over the keyboard the box on Home is as high as its
// whole lines, the line with the caret shows, and Start stays over the keyboard.
func TestHomeShowsWholeLines(t *testing.T) {
	for _, d := range []struct {
		device
		keyboard float32
	}{{aPhone, 336}, {device{name: "small", w: 360, h: 640}, 320}, {device{name: "least", w: 320, h: 568}, 253}} {
		for _, scale := range []float32{1, 1.3} {
			t.Run(d.name, func(t *testing.T) {
				r := openAsk(t, d.device)
				r.SetPreferences(ui.Preferences{TextScale: scale})
				r.write(homeField, "Find out why the uploads run twice. Add a test for a lost reply, then fix it. Then look at the other callers of the queue, and write down what each of them does.")
				r.typing(d.keyboard)
				in, _ := r.AccessNamed(homeField)
				line := 28 * scale
				lines := float32(int(in.Bounds.H/line + 0.5))
				if off := in.Bounds.H - lines*line; lines < 1 || off < -1 || off > 1 {
					t.Errorf("text %v: the box is %v high, a line is %v", scale, in.Bounds.H, line)
				}
				c, ok := r.TextCaret()
				if !ok || c.Y < in.Bounds.Y-1 || c.Y+c.H > in.Bounds.Y+in.Bounds.H+1 {
					t.Errorf("text %v: the caret is at %v (%v) in %v", scale, c, ok, in.Bounds)
				}
				if start, _ := r.AccessNamed("Start"); start.Bounds.Y+start.Bounds.H > d.h-d.keyboard+1 {
					t.Errorf("text %v: Start is at %v, under the keyboard", scale, start.Bounds)
				}
			})
		}
	}
}
