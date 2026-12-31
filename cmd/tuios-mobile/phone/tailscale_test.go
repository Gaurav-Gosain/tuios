package phone_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func openTailnet(r *rig, st phone.TailnetState) *phonetest.Tailnet {
	n := phonetest.NewTailnet(st)
	n.Changed = r.a.Redraw
	n.Now = r.Now
	r.a.Hooks.Tailnet = n
	r.a.OpenTailscale()
	r.settle()
	if st.Phase == phone.TailnetOn {
		r.shows("Ready to connect")
	}
	return n
}

// TestTailscaleSignIn goes from the first sentence to the pairing of a machine
// that the tailnet has.
func TestTailscaleSignIn(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			n := openTailnet(r, phone.TailnetState{})
			r.sees("Reach your machines from anywhere")
			r.tap("Sign in with Tailscale")
			r.sees("Sign in on the page of Tailscale")
			r.sees("Waiting for the sign-in 0:12")
			r.Advance(time.Second)
			r.sees("Waiting for the sign-in 0:13")
			var copied string
			r.a.Hooks.Copy = func(text string) { copied = text }
			r.tap("Copy the link")
			if copied != phonetest.SignInPage {
				t.Errorf("copied %q", copied)
			}
			r.tap("Cancel")
			r.sees("Reach your machines from anywhere")
			r.tap("Sign in with Tailscale")
			n.Set(phone.TailnetState{Phase: phone.TailnetSignIn, Asked: true, Since: phonetest.Now.Add(-time.Minute)})
			r.shows("Tailscale does not answer")
			r.hides("Copy the link")
			n.Set(phone.TailnetState{Phase: phone.TailnetSignIn, Asked: true, Problem: "not allowed"})
			r.shows("Tailscale refused the sign-in")
			r.sees("It says: not allowed.")
			r.tap("Try again")
			r.sees("Waiting for the sign-in 0:12")
			n.Set(phone.TailnetState{Phase: phone.TailnetApproval, Asked: true})
			r.shows("An admin must approve this device")
			n.Set(phonetest.SignedIn())
			r.shows("Ready to connect")
			r.sees("Signed in as ada\x40example.com")
			r.sees("Ready to connect")
			r.sees("Last seen yesterday")
			r.tap("nas, tuios does not answer there yet")
			r.sees("No tuios there yet? Get it from tuios.dev.")
			r.back()
			r.tap("mini, Tap to connect")
			r.sees("Open a terminal on mini.")
			r.tap("Scan the code")
			r.hides("Open a terminal on mini.")
			r.back()
			r.tap("Sign out")
			r.sees("Sign out of Tailscale?")
			r.tap("Cancel")
			r.sees("Signed in as ada\x40example.com")
		})
	}
}

// TestTailscaleSignInEnds: the page and the machine say so, a week before and
// after it.
func TestTailscaleSignInEnds(t *testing.T) {
	r := open(t, aPhone)
	st := phonetest.SignedIn()
	st.Expires = phonetest.Now.Add(3 * 24 * time.Hour)
	n := openTailnet(r, st)
	r.sees("The Tailscale sign-in of this device ends on 9\xc2\xa0December.")
	m := r.b.Machines[0]
	if words := r.a.TailnetWarning(m); words != "" {
		t.Errorf("a machine that needs no Tailscale says %q", words)
	}
	m.Inside = true
	if r.a.TailnetWarning(m) == "" {
		t.Error("a machine behind Tailscale does not say that the sign-in ends")
	}
	n.Set(phonetest.SignedIn())
	if words := r.a.TailnetWarning(m); words != "" {
		t.Errorf("months before the end it says %q", words)
	}
	n.Set(phone.TailnetState{Phase: phone.TailnetSignIn, Expired: true})
	r.shows("The sign-in ended")
	r.tap("Sign in with Tailscale")
	r.sees("Sign in on the page of Tailscale")
	r.tap("Cancel")
	r.sees("The sign-in ended")
}

// TestLostMachineOffersTailscale: a machine that only a sign-in can reach has
// that as its first button.
func TestLostMachineOffersTailscale(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		b.Machines[0] = phonetest.Down(b.Machines[0])
		b.Machines[0].NoRoute, b.Machines[0].SignIn = true, true
	})
	r.a.Hooks.Tailnet = phonetest.NewTailnet(phone.TailnetState{Phase: phone.TailnetSignIn, Expired: true})
	r.machine(r.b.Machines[0].Name)
	r.tap("Sign in with Tailscale")
	r.sees("The sign-in ended")
}

func TestWayInWords(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		b.Machines[0].Via, b.Machines[0].Way = "tuios://", "relayed"
		b.Machines[1].Via, b.Machines[1].Way = "SSH", "through Tailscale"
	})
	r.a.SetTab(phone.TabMore)
	r.settle()
	for _, words := range []string{", relayed", ", through Tailscale over SSH"} {
		r.until("no "+words, func() bool {
			return slices.ContainsFunc(r.Texts(), func(s string) bool { return strings.Contains(s, words) })
		})
	}
}
