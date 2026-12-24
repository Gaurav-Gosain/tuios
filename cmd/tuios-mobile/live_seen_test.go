package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// TestLiveLastSeen: the machine stops to answer, the app starts again, and the
// page of the machine says when the last answer came.
func TestLiveLastSeen(t *testing.T) {
	l := startLive(t, 402, 874)
	dir := t.TempDir()
	hooks := phone.Hooks{
		Keep: func(n string, data []byte) error { return os.WriteFile(filepath.Join(dir, n), data, 0o600) },
		Kept: func(n string) []byte { data, _ := os.ReadFile(filepath.Join(dir, n)); return data },
	}
	open := func(b *backend) *ui.Tester {
		l.app = phone.New(b, hooks, phone.Settings{})
		l.tt = ui.NewTesterWith(l.app.View, 402, 874, ui.TesterOptions{Dark: true})
		l.tt.Advance(time.Second)
		return l.tt
	}
	wait := func(ok func() bool) bool {
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if l.tt.Advance(20 * time.Millisecond); ok() {
				return true
			}
		}
		return false
	}
	open(l.b)
	l.silent.Store(true)
	silent := time.Now()
	if !wait(func() bool { return !l.b.Snapshot().Machines[0].Up() }) {
		t.Fatal("the link stays up")
	}
	seen := l.b.Snapshot().Machines[0].Seen
	if seen.IsZero() || seen.After(silent.Add(time.Second)) || silent.Sub(seen) > time.Minute {
		t.Fatalf("the last answer was at %v, and the link went silent at %v", seen, silent)
	}
	l.app.Redraw()
	l.tt.Advance(time.Second)
	for _, c := range l.b.conns {
		c.stop()
	}

	b, err := newBackend(l.b.dir, func() { l.app.Redraw() })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range b.conns {
			c.stop()
		}
	})
	if at := b.Snapshot().Machines[0].Seen; !at.IsZero() {
		t.Fatalf("the new start had an answer at %v", at)
	}
	open(b)
	for _, name := range []string{"More", l.machine} {
		if err := l.tt.Click(name); err != nil {
			t.Fatal(err)
		}
		l.tt.Advance(time.Second)
	}
	words := "Last seen " + seen.Format("15:04")
	if !wait(func() bool { return l.tt.HasText(words) }) {
		t.Fatalf("no %q: %q", words, l.tt.Texts())
	}
	l.shot("last-seen")
}
