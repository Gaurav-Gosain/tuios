package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func TestDraftKeepsItsRecipientAcrossAQuestion(t *testing.T) {
	p := plusAt(t, aPhone, phone.Hooks{})
	p.talk()
	const text = "Please check these two files."
	p.write(talkField, text)
	p.tap(plusName)
	p.tap(filesName)
	p.until("both attachments", func() bool { return p.named("Remove crash report.log") && p.HasText("2.4 MB") })
	check := func() {
		t.Helper()
		p.sees("To billing-split")
		field, ok := p.AccessNamed(talkField)
		if !ok || field.Value != text || !p.named("Remove crash report.log") || !p.HasText("2.4 MB") {
			t.Fatalf("the draft or its files changed: %q", p.Texts())
		}
		send, ok := p.AccessNamed("Send")
		if !ok || send.Description != "To billing-split on devbox" {
			t.Fatalf("Send describes the wrong recipient: %q", send.Description)
		}
		if len(p.queued()) != 0 || len(p.asked("carry")) != 0 {
			t.Fatal("the draft left the device")
		}
	}
	check()
	p.tap(p.starts("flaky-tests asks").Name)
	p.tap("Later: flaky-tests")
	check()
	m := &p.b.Machines[0]
	agent := &m.State.Agents[3]
	p.a.OpenAlert(phone.Row{Machine: m.Name, Agent: agent, State: agent.State})
	p.until("the other conversation", func() bool { return p.named("Message dark-mode") })
	status := m.Status
	p.loseLink()
	if p.named("Remove crash report.log") || p.HasText("2.4 MB") || p.HasText(text) {
		t.Fatal("the draft appears in another conversation")
	}
	m.Status = status
	p.a.Redraw()
	p.settle()
	p.talk()
	p.until("the original draft", func() bool { return p.named("Remove crash report.log") })
	check()
}

func TestStopAndSendHaveSeparateTargets(t *testing.T) {
	for _, d := range []device{{"small", 320, 568, 20, 0, 0, 0}, {"compact", 360, 780, 44, 0, 20, 0}, aPhone} {
		for _, scale := range []float32{1, 2} {
			r := openBilling(t, d, scale)
			r.write(talkField, "Keep the alias.")
			stop, send := r.starts("Stop").Bounds, r.starts("Send").Bounds
			if min(stop.W, stop.H, send.W, send.H) < 48 || send.X-stop.X-stop.W < 8 || send.X+send.W > d.w {
				t.Errorf("%s at %g: Stop %v and Send %v", d.name, scale, stop, send)
			}
		}
	}
}

func TestSplitConversationLeavesSpaceToWrite(t *testing.T) {
	p := smallPages[1]
	for _, scale := range []float32{1, 1.3, 1.8, 2} {
		r := openBilling(t, p.device, scale)
		if err := r.Focus(talkField); err != nil {
			t.Fatal(err)
		}
		r.Type("Keep the old name as an alias. Include a note in the changelog.")
		for _, bottom := range []float32{p.bottom, p.keyboard} {
			r.SetInsets(p.top, p.right, bottom, p.left)
			r.settle()
			field := r.starts(talkField).Bounds
			stop, send := r.starts("Stop").Bounds, r.starts("Send").Bounds
			if send.X-stop.X-stop.W < 8 || field.W < 120 || field.H < 44 || send.W < 44 || send.H < 44 || send.Y+send.H > p.h-bottom {
				t.Fatalf("At %g with inset %g, the draft is at %v and Send is at %v", scale, bottom, field, send)
			}
		}
	}
}
