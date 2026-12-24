package phone_test

import (
	"slices"
	"strings"
	"testing"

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
	r.view("Start something")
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
	r.write("Find a folder or type a path", "/srv/new")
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
