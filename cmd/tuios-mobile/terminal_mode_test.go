package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestModeChoiceOnFirstStart checks the default, saved choices and older installations.
func TestModeChoiceOnFirstStart(t *testing.T) {
	dir := t.TempDir()
	s := loadSettings(dir)
	if !s.ChooseMode || s.OnlyTerminals {
		t.Fatalf("first start: %+v", s)
	}
	for _, only := range []bool{true, false} {
		s.OnlyTerminals = only
		saveSettings(dir, s)
		if got := loadSettings(dir); got.ChooseMode || got.OnlyTerminals != only || !got.Notifications {
			t.Fatalf("saved: %+v", got)
		}
	}
	for _, name := range []string{"settings.json", "machines.json", "id_ed25519"} {
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, name), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := loadSettings(d); got.ChooseMode || got.OnlyTerminals {
			t.Errorf("upgrade from %s: %+v", name, got)
		}
	}
}

// TestOnlyTerminalsAlerts checks old notifications, actions and late replies.
func TestOnlyTerminalsAlerts(t *testing.T) {
	r := alerts(t)
	r.n.front = false
	r.items(approvalItem("1", "ls"))
	r.want("before", "1|a1: Run this command?|ls|Allow once"+reject)
	r.n.on = func() bool { return false }
	r.n.disabled = func() bool { return true }
	r.n.sync()
	r.want("after")
	r.n.action("tuios:studio:1", "once", "")
	r.n.cardAnswer("tuios:studio:1", "once")
	r.n.say("late", "Claude", "Question", "")
	r.items(questionItem("2"))
	if len(r.shown()) != 0 || len(r.sent) != 0 {
		t.Fatalf("shown %v sent %v", r.shown(), r.sent)
	}
}
