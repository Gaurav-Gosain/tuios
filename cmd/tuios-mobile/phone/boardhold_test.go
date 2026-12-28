package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestHoldACard: a long press on a card shows what a person can do with it, and
// a choice does it.
func TestHoldACard(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := theBoard(t, d)
			r.column("To do")
			r.hold(r.spot("Add a dark mode to the settings page"))
			for _, want := range []string{"Start an agent", "Move to Review", "Move to Finished", "Copy the title"} {
				if !r.named(want) {
					t.Errorf("no %q: %q", want, r.Texts())
				}
			}
			r.tap("Delete the card")
			r.until("the card is deleted", func() bool { return r.did("remove-task") })
		})
	}
}

// TestHoldACardAtWork: a card with an agent leads to it, and cannot be deleted
// under it.
func TestHoldACardAtWork(t *testing.T) {
	r := theBoard(t, aPhone)
	r.column("At work")
	r.hold(r.spot("Split the billing service"))
	r.hides("Delete the card")
	if r.named("Start an agent") {
		t.Error("a card at work starts another agent")
	}
	r.tap("Open the agent")
	r.sees("billing-split")
}

// TestHoldAWaitingCard: the menu leads to the question and does not answer it.
func TestHoldAWaitingCard(t *testing.T) {
	r := theBoard(t, aPhone)
	r.hold(r.spot("Refresh the login before it ends"))
	r.sees("Open the question")
	r.hides("Allow once")
	r.tap("Open the question")
	r.shows("Run this command?")
}

// TestHoldACardWithoutTheRight: a device that may only look gets no act that
// changes the card.
func TestHoldACardWithoutTheRight(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		b.Machines[0].Rights = phone.Rights{May: map[string]bool{"open": false, "write": false}, Table: "[hosts.my-phone]"}
	})
	r.column("To do")
	r.hold(r.spot("Add a dark mode to the settings page"))
	r.sees("Copy the title")
	r.hides("Delete the card")
	r.hides("Move to Finished")
}

// TestTheMenuStaysAtItsCard: on a tablet the menu of a card opens under the card,
// in the middle columns too, and the one of the last column stays in the window.
func TestTheMenuStaysAtItsCard(t *testing.T) {
	r := theBoard(t, aTablet)
	for _, title := range []string{"Split the billing service", "Refresh the login before it ends", "Keep the theme after a reload", "Update the packages"} {
		card := r.starts(title).Bounds
		r.hold(r.spot(title))
		menu := r.box("Menu of " + title)
		if menu.X > card.X+card.W || menu.X+menu.W < card.X || menu.X+menu.W > aTablet.w {
			t.Errorf("%s: the card is at %v and its menu at %v", title, card, menu)
		}
		r.tap("Copy the title")
	}
}
