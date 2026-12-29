package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestRespondIgnoresActivityOutsideDialog(t *testing.T) {
	for _, tc := range []struct{ id, fixture, action, value, key string }{
		{"antigravity", "create", "approve", "", "1"},
		{"claude-code", "permission", "approve", "", "1"},
		{"cline", "choices", "choose", "1", "1"},
		{"codex", "approval", "approve", "", "y"},
		{"copilot", "folder", "approve", "", "1"},
		{"crush", "yes-no", "approve", "", "y"},
		{"gemini-cli", "numbered", "approve", "", "1"},
		{"goose", "allow", "deny", "", "\r"},
		{"hermes", "command", "deny", "", "4"},
		{"kilo", "permission", "deny", "", "\x1b"},
		{"kimi", "choice", "choose", "1", "1"},
		{"letta", "bash", "approve", "", "1"},
		{"maki", "once", "approve", "", "y"},
		{"opencode", "reject", "deny", "", "\x1b"},
		{"pi", "selector", "choose", "1", "\r"},
		{"qwen", "numbered", "approve", "", "1"},
		{"vibe", "permission", "approve", "", "y"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			sess, a, _ := twoWindowSession(t, d, "identity")
			data, err := os.ReadFile("../../harness/testdata/screens/" + tc.id + "-" + tc.fixture + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			_, body, _ := strings.Cut(string(data), "\n---\n")
			if tc.id == "goose" {
				body = strings.NewReplacer("● Always", "○ Always", "○ Deny", "● Deny").Replace(body)
			}
			dir := t.TempDir()
			for _, tick := range []string{"1", "2", "3"} {
				screen := strings.Replace(body, "esc to cancel", "esc to cancel  "+tick+" needs you", 1)
				var rows []string
				for _, line := range strings.Split(screen, "\n") {
					if strings.TrimSpace(line) != "" {
						rows = append(rows, line)
					}
				}
				rows = append([]string{"background output " + tick}, rows...)
				rows = append(rows, "12:00:0"+tick+" · $0.0"+tick+" · "+tick+" needs you")
				if err := os.WriteFile(filepath.Join(dir, tick), []byte(strings.Join(rows, "\r\n")), 0600); err != nil {
					t.Fatal(err)
				}
			}
			shell := "/bin/sh"
			if tc.id == "crush" {
				shell = filepath.Join(dir, "crush")
				testutil.CopyBash(t, shell)
			}
			script := `cd "$1"
stty raw -echo
draw() { printf '\033[2J\033[H'; cat "$1"; }
draw 1
while [ ! -f advance ]; do sleep 0.02; done
draw 2
dd bs=1 count=1 >got 2>/dev/null
draw 3
sleep 60
`
			if err := os.WriteFile(filepath.Join(dir, "show"), []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			pty, err := d.resolvePTYForTarget(sess, a)
			if err != nil {
				t.Fatal(err)
			}
			c := dialVerb(t, sp)
			tui := attachTUI(t, sp, "identity")
			if err := pty.Resize(130, 32); err != nil {
				t.Fatal(err)
			}
			runInPane(t, d, sess, a, shell+" "+dir+"/show "+dir)
			eventually(t, "first dialog", 5*time.Second, func() bool {
				if !strings.Contains(pty.CaptureContent(false, false), "12:00:01") {
					return false
				}
				v, _ := screenVerdict(pty, tc.id, d.agentMatcher.registry)
				if _, _, err := sess.ApplyAgentReport(a, AgentReport{State: AgentStateNeedsInput, Source: AgentSourceScreen, Harness: tc.id, Message: v.message, Kind: v.kind}); err != nil {
					t.Fatal(err)
				}
				return peek(t, c, "identity", a)["answerable"] == true
			})
			before := peek(t, c, "identity", a)
			if err := os.WriteFile(filepath.Join(dir, "advance"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			eventually(t, "clock tick", 3*time.Second, func() bool { return strings.Contains(pty.CaptureContent(false, false), "12:00:02") })
			after := peek(t, c, "identity", a)
			if after["partial"] == true {
				if after["prompt_id"] == before["prompt_id"] {
					t.Error("the reader is not sure of the top of the dialog, and the prompt id does not hold the row above it")
				}
				before = after
			}
			if after["prompt_id"] != before["prompt_id"] || after["answerable"] != true {
				t.Errorf("clock changed prompt %v to %v, timestamps %v %v", before["prompt_id"], after["prompt_id"], before["state_at"], after["state_at"])
				before = after
			}
			resp := callVerb(t, c, "respond", map[string]any{"session": "identity", "window": a, "action": tc.action, "value": tc.value, "prompt_id": before["prompt_id"], "human_nonce": tui.HumanNonce(), "timeout": 350})
			if result(t, resp)["settled_by"] != "timeout" {
				t.Fatalf("response %v", resp)
			}
			eventually(t, "the key and the tick after it", 5*time.Second, func() bool {
				return strings.Contains(pty.CaptureContent(false, false), "12:00:03")
			})
			if got, _ := os.ReadFile(filepath.Join(dir, "got")); string(got) != tc.key {
				t.Fatalf("received %q, response %v", got, resp)
			}
		})
	}
}

func TestDialogIdentityIncludesLastWrappedRow(t *testing.T) {
	reg, errs := harness.Load()
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	id := func(output, last string) string {
		rows := []string{output, "Would you like to run the following command?", "$ printf '%s' \\", last, "› 1. Yes, proceed (y)", "  2. No (esc)", "Press enter to confirm or esc to cancel"}
		p, ok := reg.PanePrompt("codex", rows)
		if !ok || !p.Answerable() {
			t.Fatal("missing approval")
		}
		return promptID(WindowState{}, "codex", p)
	}
	if id("busy", "  one") != id("idle", "  one") {
		t.Error("included activity above the wrapped command")
	}
	if id("busy", "  one") == id("busy", "  two") {
		t.Fatal("ignored wrapped command")
	}
}

func TestDialogIdentityIgnoresCursor(t *testing.T) {
	reg, errs := harness.Load()
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for _, tc := range []struct{ id, fixture, from, cleared, to, selected string }{
		{"codex", "approval", "› 1.", "  1.", "  2.", "› 2."},
		{"goose", "allow", "● Always", "○ Always", "○ Deny", "● Deny"},
		{"antigravity", "create", "> 1.", "  1.", "  2.", "> 2."},
		{"claude-code", "permission", "❯ 1.", "  1.", "  2.", "❯ 2."},
		{"qwen", "numbered", "● 2.", "  2.", "  1.", "● 1."},
		{"pi", "selector", " → Blue", "   Blue", "   Green", " → Green"},
		{"cline", "choices", "  ❯ Green", "    Green", "    Red", "  ❯ Red"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			data, err := os.ReadFile("../../harness/testdata/screens/" + tc.id + "-" + tc.fixture + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			_, body, _ := strings.Cut(string(data), "\n---\n")
			moved := strings.NewReplacer(tc.from, tc.cleared, tc.to, tc.selected).Replace(body)
			p, ok := reg.PanePrompt(tc.id, strings.Split(body, "\n"))
			q, ok2 := reg.PanePrompt(tc.id, strings.Split(moved, "\n"))
			if !ok || !ok2 || !p.Answerable() || !q.Answerable() || promptID(WindowState{}, tc.id, p) != promptID(WindowState{}, tc.id, q) {
				t.Fatalf("cursor changed dialog: %q to %q", p.IdentityLines(), q.IdentityLines())
			}
		})
	}
}
