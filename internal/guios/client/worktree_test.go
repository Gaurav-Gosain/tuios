package client

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestWorktreeRequest(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v, %s", args, err, out)
		}
	}
	head, defaultTip := strings.Repeat("1", 40), strings.Repeat("2", 40)
	for ref, id := range map[string]string{"HEAD": head, "refs/remotes/origin/trunk": defaultTip, "refs/heads/topic": head} {
		if err := os.WriteFile(filepath.Join(dir, ".git", ref), []byte(id+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, branch, base, want string
	}{
		{"default", "fix/docs", "", defaultTip},
		{"current", "fix/docs", "HEAD", head},
		{"existing", "topic", "", ""},
		{"ordinary", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left, right := net.Pipe()
			defer left.Close()
			defer right.Close()
			_ = right.SetDeadline(time.Now().Add(3 * time.Second))
			c := &Client{vc: daemonclient.New(left, nil), closed: make(chan struct{})}
			done := make(chan error, 1)
			go func() {
				_, err := c.dispatch("create", proto.CreateParams{
					Name: "notes", Dir: dir, Worktree: tc.branch, Base: tc.base, Cols: 90, Rows: 30,
				})
				done <- err
			}()
			var req struct {
				ID     int
				Verb   string
				Params map[string]any
			}
			if err := json.NewDecoder(right).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if tc.branch == "" {
				if req.Verb != "new-session" || req.Params["cwd"] != dir || req.Params["width"] != float64(90) {
					t.Errorf("ordinary create went to %q with folder %v", req.Verb, req.Params["cwd"])
				}
			} else {
				want := map[string]any{"repo": dir, "branch": tc.branch, "base": tc.want, "name": "notes"}
				if req.Verb != "new-worktree" || !reflect.DeepEqual(req.Params, want) {
					t.Errorf("got %q with branch %v and base %v", req.Verb, req.Params["branch"], req.Params["base"])
				}
			}
			if err := json.NewEncoder(right).Encode(map[string]any{"id": req.ID, "error": map[string]string{"code": "git_failed", "message": "test refusal"}}); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("create ignored the refusal")
				}
			case <-time.After(time.Second):
				t.Fatal("create did not stop after the refusal")
			}
		})
	}
}

func TestWorktreeHiddenHostedPane(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	_ = right.SetDeadline(time.Now().Add(5 * time.Second))
	c := newClient(daemonclient.New(left, nil), "")
	dir := t.TempDir()
	done := make(chan error, 1)
	go func() {
		dec, enc := json.NewDecoder(right), json.NewEncoder(right)
		for {
			var req struct {
				ID   int
				Verb string
			}
			if err := dec.Decode(&req); err != nil {
				done <- err
				return
			}
			result := map[string]any{}
			switch req.Verb {
			case "list-sessions":
				result["sessions"] = []sessionRow{{ID: "s", Name: "sample"}}
			case "list-windows":
				result["current_workspace"] = 1
				result["windows"] = []windowRow{{ID: "far", Workspace: 2, Host: "other", Cwd: dir}}
			case "session-info":
				result["tui_attached"] = true
			}
			if err := enc.Encode(map[string]any{"id": req.ID, "result": result}); err != nil {
				done <- err
				return
			}
			if req.Verb == "layout-tree" {
				done <- nil
				return
			}
		}
	}()
	st, err := c.st.build()
	if err != nil || len(st.Sessions) != 1 {
		t.Fatalf("build failed: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	s := st.Sessions[0]
	if len(s.Panes) != 0 || len(s.Others) != 1 || s.Others[0].Host != "other" {
		t.Fatal("expected one hosted pane on another workspace")
	}
	if s.WorktreeDir() != "" {
		t.Fatal("the empty workspace borrowed a hosted folder for local Git")
	}
}
