package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestMuteAnAgent: a long press on the row of an agent mutes it on this device. The
// settings list it, and each place can take that back.
func TestMuteAnAgent(t *testing.T) {
	var saved phone.Settings
	r := openSet(t, aPhone, keeps(&saved), phone.Settings{Notifications: true}, sleeping)
	r.hold(mid(r.starts("dark-mode, ").Bounds))
	r.tap("Mute this agent")
	if !saved.Mutes("devbox", "w5") || saved.Mutes("devbox", "w1") {
		t.Fatalf("muted %v", saved.Muted)
	}
	ask := dc.AttentionItem{Kind: dc.AttentionApproval, Window: "w5"}
	if saved.AlertsFor("devbox", &ask) {
		t.Fatal("a muted agent notifies")
	}
	r.hold(mid(r.starts("dark-mode, ").Bounds))
	r.sees("Unmute this agent")
	r.back()
	r.settings("Notifications")
	r.sees("Muted agents")
	r.tap("dark-mode")
	if saved.Mutes("devbox", "w5") || !saved.AlertsFor("devbox", &ask) {
		t.Fatalf("muted %v", saved.Muted)
	}
	r.hides("Muted agents")
}

// TestTheGroupsOfNotifications: questions are on and the rest is off until the
// person turns it on. Each group has its own switch.
func TestTheGroupsOfNotifications(t *testing.T) {
	var saved phone.Settings
	r := openSet(t, aPhone, keeps(&saved), phone.Settings{Notifications: true})
	r.settings("Notifications")
	r.flip("An agent you talk to finished")
	if !saved.Notifications || !saved.NotifyFinished || saved.NotifyProblems {
		t.Fatalf("saved %+v", saved)
	}
	r.flip("Problems")
	r.flip("An agent needs your answer")
	if saved.Notifications || !saved.NotifyFinished || !saved.NotifyProblems {
		t.Fatalf("saved %+v", saved)
	}
}
