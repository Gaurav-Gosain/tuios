package tuie2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestNewWindowWorkspaceNew holds new-window --workspace new (issue #2714):
// the window opens on the first empty workspace, as the + button does, and
// the command prints the workspace it used.
//
// How this could pass wrongly: the window could land on the current
// workspace and the printed number still be right by luck. Each step reads
// list-windows back and names the workspace the window must be on, and the
// second "new" must skip the workspace the first one filled.
func TestNewWindowWorkspaceNew(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "wsnew"
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	workspaceOf := func(name string) int {
		t.Helper()
		out, err := tuiosCLI(t, base, "list-windows", "-s", sess, "--json")
		if err != nil {
			t.Fatalf("list-windows: %v\n%s", err, out)
		}
		var l struct {
			Windows []struct {
				Name      string `json:"display_name"`
				Workspace int    `json:"workspace"`
			} `json:"windows"`
		}
		if err := json.Unmarshal([]byte(out), &l); err != nil {
			t.Fatalf("read list-windows: %v\n%s", err, out)
		}
		for _, w := range l.Windows {
			if w.Name == name {
				return w.Workspace
			}
		}
		t.Fatalf("no window %q in list-windows:\n%s", name, out)
		return 0
	}

	out, err := tuiosCLI(t, base, "new-window", "first", "-s", sess, "--workspace", "new", "--no-focus", "--json")
	if err != nil {
		t.Fatalf("new-window --workspace new --json: %v\n%s", err, out)
	}
	var res struct {
		Workspace int `json:"workspace"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("read new-window --json: %v\n%s", err, out)
	}
	if res.Workspace != 2 {
		t.Fatalf("--workspace new reported workspace %d, want 2 (workspace 1 has the first pane)\n%s", res.Workspace, out)
	}
	if got := workspaceOf("first"); got != 2 {
		t.Fatalf("window first is on workspace %d, want 2", got)
	}

	out, err = tuiosCLI(t, base, "new-window", "second", "-s", sess, "--workspace", "new", "--no-focus")
	if err != nil {
		t.Fatalf("new-window --workspace new: %v\n%s", err, out)
	}
	if !strings.Contains(out, "second  workspace 3") {
		t.Fatalf("new-window --workspace new printed %q, want the name and workspace 3", strings.TrimSpace(out))
	}
	if got := workspaceOf("second"); got != 3 {
		t.Fatalf("window second is on workspace %d, want 3", got)
	}

	if out, err := tuiosCLI(t, base, "new-window", "-s", sess, "--workspace", "next"); err == nil || !strings.Contains(out, "workspace number or new") {
		t.Fatalf("--workspace next: want an error that names the values, got err=%v\n%s", err, out)
	}
}
