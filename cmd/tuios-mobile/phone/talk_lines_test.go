package phone_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var thePhone = device{"phone", 393, 852, 59, 0, 34, 0}

// crewLine is the line of n helpers, with a question over the message box or
// without one.
func crewLine(n int, asks bool) string {
	lines := map[int][2]string{
		1:  {"Helper parser-tests, Running go test ./internal/parse", "Helper parser-tests, Running go test ./internal/parse"},
		2:  {"1 needs you, 1 at work", "2 helpers, 1 at work"},
		15: {"2 need you, 11 at work", "15 helpers, 11 at work"},
		60: {"9 need you, 43 at work", "60 helpers, 43 at work"},
	}[n]
	if asks {
		return lines[1]
	}
	return lines[0]
}

// chat is the height of the conversation, which has the line of the helpers as
// its last row.
func (r *rig) chat() float32 {
	r.a.ChatHeight()
	r.settle()
	r.settle()
	return r.a.ChatHeight()
}

// TestHelpersLeaveTheChatItsRoom: any number of helpers takes one line of the
// conversation, which keeps most of the screen. A question to the person adds
// one line over the message box, whatever the number of questions.
func TestHelpersLeaveTheChatItsRoom(t *testing.T) {
	for _, x := range []struct{ scale, least float32 }{{1, 0.6}, {1.3, 0.5}} {
		for _, n := range []int{0, 1, 2, 15, 60} {
			for _, asks := range []bool{false, true} {
				t.Run(fmt.Sprintf("%d at %.1f, asks %v", n, x.scale, asks), func(t *testing.T) {
					r := openBilling(t, thePhone, x.scale, func(b *phonetest.Backend) {
						b.AddCrew(n)
						if st := &b.Machines[0].State; !asks {
							st.Items = nil
							st.Inbox = appui.BuildInbox(st.Agents, nil)
						}
					})
					part := r.chat() / thePhone.h
					t.Logf("the conversation has %.1f%% of the height", part*100)
					if part < x.least {
						t.Errorf("the conversation has %.1f%% of the height, want %.0f%%", part*100, x.least*100)
					}
					if n == 0 {
						return
					}
					line, ok := r.AccessNamed(crewLine(n, asks))
					if !ok {
						t.Fatalf("no line for the helpers: %q", r.Texts())
					}
					if line.Bounds.H > 48*x.scale {
						t.Errorf("the line of the helpers is %.0f high", line.Bounds.H)
					}
				})
			}
		}
	}
}

// TestTheHelpersSheet: a press on the line lists the helpers, and a press on
// one opens its conversation.
func TestTheHelpersSheet(t *testing.T) {
	r := openBilling(t, thePhone, 1, func(b *phonetest.Backend) { b.AddCrew(15) })
	r.tap(crewLine(15, true))
	for _, want := range []string{"Need you", "At work", "Finished", "Asks: Keep the old column?", "Stop parser-tests", "Stop all"} {
		if !r.HasText(want) && !r.named(want) {
			t.Errorf("%q does not show: %q", want, r.Texts())
		}
	}
	r.tap("invoice-schema, Asks: Keep the old column?")
	if r.named("Stop all") || r.named(crewLine(15, true)) || !r.HasText("invoice-schema") {
		t.Errorf("the conversation of the helper does not show: %q", r.Texts())
	}
}

// TestListsOfTheChatKeepOneLine: more waiting messages take no more of the
// conversation than one does.
func TestListsOfTheChatKeepOneLine(t *testing.T) {
	high := map[int]float32{}
	for _, n := range []int{1, 20} {
		r := openBilling(t, thePhone, 1, func(b *phonetest.Backend) {
			for i := range n {
				b.Waiting = append(b.Waiting, phone.Queued{ID: strconv.Itoa(i), Preview: "Then look at the refund path. It has the same bug."})
			}
		})
		high[n] = r.chat()
		if high[n] < thePhone.h/2 {
			t.Errorf("with %d messages the conversation is %.0f high", n, high[n])
		}
	}
	if high[1] != high[20] {
		t.Errorf("1 message leaves %.0f to the conversation, and 20 leave %.0f", high[1], high[20])
	}
}

// TestMailWithHelpersIsOneLine: two messages before an answer fold into one
// line, and a press shows them.
func TestMailWithHelpersIsOneLine(t *testing.T) {
	r := openBilling(t, thePhone, 1, func(b *phonetest.Backend) {
		b.Talks["w4"] = appui.Page{Entries: phonetest.OtherTalk(), Cursor: "c1"}
		b.AddHelpers()
	})
	const line = "2 messages with helpers"
	r.until("the line", func() bool { return r.named(line) })
	if r.HasText("Parsers moved. Update flags.md.") {
		t.Error("the mail shows before a press")
	}
	r.tap(line)
	if !r.HasText("Parsers moved. Update flags.md.") {
		t.Errorf("the mail does not show: %q", r.Texts())
	}
}

// TestAQuestionHasOnePlace: the line of the helpers says that they need the
// person only while no question shows over the message box.
func TestAQuestionHasOnePlace(t *testing.T) {
	r := openBilling(t, thePhone, 1, func(b *phonetest.Backend) {
		b.AddCrew(15)
		st := &b.Machines[0].State
		st.Items = slices.DeleteFunc(st.Items, func(it dc.AttentionItem) bool { return !strings.HasPrefix(it.ID, "crew") })
		st.Inbox = appui.BuildInbox(st.Agents, st.Items)
	})
	for _, bar := range []string{"invoice-schema-2 asks a question. 1\xc2\xa0more", "invoice-schema asks a question"} {
		if !r.named(crewLine(15, true)) || r.HasText("2 need you") {
			t.Errorf("two places say that a helper asks: %q", r.Texts())
		}
		r.tap(bar)
		name, _, _ := strings.Cut(bar, " ")
		r.tap("Later: " + name)
	}
	if !r.named(crewLine(15, false)) || !r.HasText("2 need you") {
		t.Errorf("no place says that two helpers ask: %q", r.Texts())
	}
}
