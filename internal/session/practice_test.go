//go:build !js

package session

import (
	"os"
	"testing"
)

func TestTourPractice(t *testing.T) {
	prev, _ := resurrectionDirOverride.Load().(string)
	resurrectionDirOverride.Store(t.TempDir())
	t.Cleanup(func() { resurrectionDirOverride.Store(prev) })
	for _, name := range []string{"work", "draft", "review"} {
		path, err := getResurrectionPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if b, err := os.ReadFile(path); err != nil || string(b) != name {
				t.Errorf("practice changed %s", name)
			}
		})
	}
	for _, stop := range []int{1, 3, 4, 6} {
		p := new(Practice)
		defer p.Close()
		if err := p.Start(); err != nil {
			t.Fatal(err)
		}
		var pane *PTY
		for _, action := range []string{"create", "rename", "move", "detach", "restore", "close"}[:stop] {
			if p.Done(action) {
				t.Fatalf("early %s", action)
			}
			if err := p.Do(action); err != nil || !p.Done(action) {
				t.Fatalf("%s: %v", action, err)
			}
			if pane == nil {
				pane = p.work.GetPTY(p.pane.PTYID)
				if pane == nil {
					t.Fatal("no practice pane")
				}
			}
			if action == "move" || action == "detach" || action == "restore" {
				if got := p.review.GetPTY(p.pane.PTYID); got != pane || got.IsExited() {
					t.Fatalf("lost the running pane on %s", action)
				}
			}
		}
		p.Close()
		if p.manager != nil || p.work.GetPTY(p.pane.PTYID) != nil || p.review.GetPTY(p.pane.PTYID) != nil {
			t.Fatalf("practice left a pane at %d", stop)
		}
	}
}

func TestTourPracticeSessions(t *testing.T) {
	p := new(Practice)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, step := range []struct {
		action, name   string
		pane, attached int
	}{
		{"", "", 0, 0}, {"create", "draft", 0, 0}, {"rename", "review", 0, 0}, {"move", "review", 1, 1},
		{"detach", "review", 1, -1}, {"restore", "review", 1, 1}, {"close", "", -1, -1},
	} {
		if step.action != "" {
			if err := p.Do(step.action); err != nil {
				t.Fatal(err)
			}
		}
		rows := p.Sessions()
		names := []string{"work", step.name}
		switch {
		case step.pane < 0:
			names = nil
		case step.name == "":
			names = names[:1]
		}
		if len(rows) != len(names) {
			t.Fatalf("%s: got %d sessions, want %d", step.action, len(rows), len(names))
		}
		for i, row := range rows {
			if row.Name != names[i] || row.Attached != (i == step.attached) || row.WindowCount != len(row.Windows) || (row.WindowCount > 0) != (i == step.pane) {
				t.Fatalf("%s: wrong session row %+v", step.action, row)
			}
			if i == step.pane && (row.WindowCount != 1 || row.Windows[0].Title != "build" || row.Windows[0].ID != p.pane.ID) {
				t.Fatalf("%s: wrong pane %+v", step.action, row.Windows)
			}
		}
	}
}
