package phone

import (
	"fmt"
	"strings"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestAnswersFollowAShortMail: on a tablet, what a person can do with a mail
// stands right below it. A mail longer than the page keeps it at the bottom.
func TestAnswersFollowAShortMail(t *testing.T) {
	const w, h = 1280, 800
	mail := dc.AttentionItem{ID: "a1", Kind: dc.AttentionMail, Session: "web", Window: "w1", Name: "reader", Harness: "claude-code", Summary: "The build is green on both machines."}
	r := askApp(t, w, h, mail)
	r.openItem("a1")
	title, below := r.at("Mail from reader").Bounds, r.at("Open the terminal").Bounds
	if gap := below.Y - title.Y - title.H; gap > 100 {
		t.Errorf("the buttons are %v below the title of a short mail", gap)
	}
	var lines []string
	for i := range 80 {
		lines = append(lines, fmt.Sprintf("Line %d of the mail.", i))
	}
	mail.Summary = strings.Join(lines, "\n\n")
	r = askApp(t, w, h, mail)
	r.openItem("a1")
	if at := r.at("Open the terminal").Bounds; at.Y < h*0.6 || at.Y+at.H > h {
		t.Errorf("the buttons of a long mail are at %v on a page of %v", at, h)
	}
}

// TestALostMachineTakesNoWords: the page of a request has no box for a reason
// while its machine is away. Words that are there stay, and nothing sends them.
func TestALostMachineTakesNoWords(t *testing.T) {
	const field = "Reject and say why"
	r := askApp(t, 390, 844, heldBash("r1", "go vet ./..."))
	r.openItem("a1")
	r.at(field)
	r.link(dc.TransportDown, 1)
	r.pass(time.Second)
	if _, ok := r.AccessNamed(field); ok {
		t.Error("the box shows while the machine is away")
	}
	r.link(dc.TransportUp, 2)
	r.pass(time.Second)
	if err := r.Focus(field); err != nil {
		t.Fatal(err)
	}
	r.Type("Run the tests first")
	r.settle()
	r.link(dc.TransportDown, 2)
	r.pass(time.Second)
	if err := r.Focus("Back"); err != nil {
		t.Fatal(err)
	}
	r.pass(time.Second)
	if got := r.at(field).Value; got != "Run the tests first" {
		t.Errorf("the box has %q while the machine is away", got)
	}
	if n := r.at("Send"); !n.Disabled {
		t.Error("Send takes a press while the machine is away")
	}
	r.answers()
}
