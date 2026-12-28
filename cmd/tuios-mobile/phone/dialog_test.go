package phone_test

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func allows(rights ...string) phone.Rights {
	may := map[string]bool{}
	for _, name := range []string{"list", "mail", "open", "write", "respond", "files", "preview", "transcripts"} {
		may[name] = slices.Contains(rights, name)
	}
	return phone.Rights{May: may, Table: "[hosts.tab-1]"}
}

// TestSureAsksFirst: only the button that names the loss does it, not Cancel
// and not Back.
func TestSureAsksFirst(t *testing.T) {
	r := open(t, aPhone)
	ran := make(chan string, 9)
	ask := func() {
		r.a.AskSure("Forget devbox?", "You must add it again.", "Forget", func() { ran <- "forget" })
		r.settle()
		r.sees("Forget devbox?")
	}
	ask()
	r.tap("Cancel")
	r.hides("Forget devbox?")
	ask()
	r.back()
	r.hides("Forget devbox?")
	if len(ran) != 0 {
		t.Fatal("it ran without a yes")
	}
	ask()
	r.tap("Forget")
	r.hides("Forget devbox?")
	r.until("it did not run", func() bool { return len(ran) == 1 })
}

func TestNameIsAsked(t *testing.T) {
	r := open(t, aPhone)
	got := make(chan string, 9)
	ask := func() {
		r.a.AskName("Rename the project", "Rename", "", func(v string) { got <- v })
		r.settle()
	}
	ask()
	r.tap("Rename")
	r.sees("Rename the project")
	r.tap("Cancel")
	ask()
	r.Type("  api  ")
	r.settle()
	r.tap("Rename")
	r.until("no name", func() bool { return len(got) == 1 })
	if v := <-got; v != "api" {
		t.Fatalf("the name is %q", v)
	}
}

// TestMissingRightSaysHow: an action that this device may not do shows the line
// to change and sends nothing.
func TestMissingRightSaysHow(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list", "mail") })
	if !r.a.May("devbox", "list") || !r.a.May("laptop", "write") {
		t.Fatal("a right that is there, or not known, is refused")
	}
	if r.a.May("devbox", "write") {
		t.Fatal("the app may write")
	}
	r.settle()
	r.sees("devbox does not let this device type in terminals or change them.")
	r.sees("tuios config edit on devbox")
	r.sees("[hosts.tab-1]")
	r.sees(`allow = [..., "write"]`)
	if calls := r.b.Calls(); len(calls) != 0 {
		t.Fatalf("the app called %q", calls)
	}
}

// TestRightGivenClosesTheDialog: the dialog goes when the machine says that the
// right is there.
func TestRightGivenClosesTheDialog(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list", "write") })
	r.a.Offer("devbox", "write")
	r.until("the dialog stays", func() bool { return r.HasText("devbox allows it now. Try again.") })
	r.hides("does not let this device type in panes")
}

func TestTheMachineIsAskedForTheRight(t *testing.T) {
	asked := make(chan string, 9)
	h := phone.Hooks{AskAccess: func(m, access string) (string, error) {
		asked <- m + " " + access
		return "refused", nil
	}}
	r := openWith(t, aPhone, h, func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list") })
	r.a.May("devbox", "open")
	r.settle()
	r.tap("Ask devbox")
	r.until("no answer shows", func() bool { return r.HasText("The answer on devbox was No.") })
	if got := <-asked; got != "devbox open" {
		t.Fatalf("asked %q", got)
	}
}

// TestAlertOffersOnlyWhatTheDeviceMayDo: a notification has no answer buttons
// on a machine that refuses the answers of this device.
func TestAlertOffersOnlyWhatTheDeviceMayDo(t *testing.T) {
	al := phone.AlertFor(*phone.BuildInbox(phonetest.New().Machines, "").Decision, nil, false)
	if len(al.Actions) == 0 {
		t.Fatalf("no answers: %+v", al)
	}
	if got := al.HeldTo("devbox", allows("list", "respond")); len(got.Actions) != len(al.Actions) || got.Body != al.Body {
		t.Fatalf("with the right: %+v", got)
	}
	if got := al.HeldTo("devbox", phone.Rights{}); len(got.Actions) != len(al.Actions) {
		t.Fatalf("with rights that are not known: %+v", got)
	}
	if got := al.HeldTo("devbox", allows("list")); len(got.Actions) != 0 || got.Body != al.Body+"\ndevbox does not let this device answer agents." {
		t.Fatalf("without the right: %+v", got)
	}
}
