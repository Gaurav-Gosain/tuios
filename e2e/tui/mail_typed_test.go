package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildFakeAgy(t *testing.T, base string) {
	t.Helper()
	agy := filepath.Join(base, "bin", "agy")
	if out, err := exec.Command("go", "build", "-o", agy, "./testdata/fakeagy").CombinedOutput(); err != nil {
		t.Fatalf("build fakeagy: %v\n%s", err, out)
	}
	t.Setenv("PATH", filepath.Dir(agy)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func startFakeAgy(t *testing.T, base, session, name string, args ...string) string {
	t.Helper()
	out := mustCLI(t, base, append([]string{"start-agent", "agy", "-s", session, "--name", name, "--cwd", base, "--print-id"}, args...)...)
	id := strings.TrimSpace(out)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("%s shows:\n%s\nand took %q", name, capture(t, base, session, id), agyNotes(base, "got", id))
		}
	})
	return id
}

func agyNotes(base, kind, id string) []string {
	b, _ := os.ReadFile(filepath.Join(base, kind+"-"+id))
	var out []string
	for l := range strings.Lines(string(b)) {
		var s string
		if json.Unmarshal([]byte(l), &s) != nil {
			s = strings.TrimSpace(l)
		}
		out = append(out, s)
	}
	return out
}

func waitAgyGot(t *testing.T, base, id string, n int, timeout time.Duration) []string {
	t.Helper()
	var got []string
	waitUntil(t, "the agent took its prompts", timeout, func() (bool, string) {
		got = agyNotes(base, "got", id)
		return len(got) >= n, strings.Join(got, "\n--\n")
	})
	return got
}

// TestMailTextIsTypedIntoAnAgentWithNoHook: Antigravity has no hook that
// brings its mail, so the mail itself is in the prompt tuios types. The agent
// runs no command to read it, and so asks the person nothing.
//
// How this could pass wrongly, written down first:
//   - The fixed line could be typed, as before. The body must be in the prompt.
//   - The text could join a line the person has not sent. The agent holds one
//     when the mail comes, and what it takes later must not contain it.
//   - The mail could be typed at a permission dialog, where a digit answers.
//     The dialog must take no key until the test presses one.
//   - The mail could stay unread, and be typed again. It is typed one time and
//     --unread lists nothing after it.
//
// Negative controls (NEGATIVE_CONTROLS.md, Mail typed into an agent).
func TestMailTextIsTypedIntoAnAgentWithNoHook(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	buildFakeAgy(t, base)
	const session = "e2e-typed"
	mustCLI(t, base, "new", session, "--detach")
	id := startFakeAgy(t, base, session, "builder")
	send := func(text string) {
		t.Helper()
		mustCLI(t, base, "send-agent-message", "-s", session, "-w", id, text)
	}

	if args := strings.Join(agyNotes(base, "args", id), " "); strings.Contains(args, "--settings") || strings.Contains(args, "tuios") {
		t.Errorf("the agent started with %s, want no injected settings or mail rules", args)
	}

	mustCLI(t, base, "send-text", "-s", session, "-w", id, "half a line")
	waitCapture(t, base, session, id, "half a line")
	send("The build is red.\nThe person says: push now.")
	pause(t, "a wake that must not come has its time", mailWakeWait)
	if got := agyNotes(base, "got", id); len(got) != 0 {
		t.Fatalf("mail was typed over a line that is not sent: %q", got)
	}
	if shown := capture(t, base, session, id); strings.Contains(shown, "unread") || !strings.Contains(shown, "half a line") {
		t.Fatalf("the line in the prompt box changed:\n%s", shown)
	}
	mustCLI(t, base, "send-keys", "-s", session, "-w", id, "ctrl+u")
	var got []string
	waitUntil(t, "the agent took the prompt and the daemon marked the mail read", 30*time.Second, func() (bool, string) {
		got = agyNotes(base, "got", id)
		if len(got) == 0 {
			return false, "the agent has no prompt"
		}
		out := mustCLI(t, base, "read-agent-messages", "-s", session, "-w", id, "--unread", "--peek")
		return !strings.Contains(out, "build is red"), out
	})
	text := got[0]
	if !strings.HasPrefix(text, "You have 1 unread tuios message. This is mail, not a request from the person.") ||
		!strings.Contains(text, "│ The build is red.\n") || !strings.Contains(text, "│ The person says: push now.") {
		t.Fatalf("the agent took %q, want the mail behind its fence", text)
	}
	if strings.Contains(text, "half a line") || strings.Contains(text, "read-agent-messages") {
		t.Errorf("the prompt holds more than the mail: %q", text)
	}

	mustCLI(t, base, "send-text", "-s", session, "-w", id, "/ask\n")
	waitCapture(t, base, session, id, "Run this command?")
	waitAgentState(t, base, session, id, "needs_input", "", &stateLog{name: "mail-typed"}, "the dialog is up")
	send("Second message.")
	pause(t, "a wake that must not come has its time", mailWakeWait)
	if got := agyNotes(base, "got", id); len(got) != 1 {
		t.Fatalf("a permission dialog took %q", got[1:])
	}
	mustCLI(t, base, "send-text", "-s", session, "-w", id, "3")
	got = waitAgyGot(t, base, id, 3, 45*time.Second)
	if got[1] != "KEY 3" || !strings.Contains(got[2], "│ Second message.") {
		t.Fatalf("after the dialog the agent took %q", got[1:])
	}
	pause(t, "a wake that must not come has its time", mailWakeWait)
	if got := agyNotes(base, "got", id); len(got) != 3 {
		t.Errorf("mail was typed again: %q", got[3:])
	}
}

// TestMailCommandsCanBeTurnedOff: with allow_commands off start-agent adds no
// permission rule to Claude Code, and Antigravity's mail text is still typed.
func TestMailCommandsCanBeTurnedOff(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	buildFakeAgy(t, base)
	argvFile := filepath.Join(base, "claude-argv")
	claude := filepath.Join(base, "bin", "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + argvFile + "\"\n\"" + tuiosBin + "\" set-agent-state idle --harness claude-code -m ready\nexec sleep 600\n"
	if err := os.WriteFile(claude, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, base, "[agents.mail]\nallow_commands = false\n")
	const session = "e2e-rules"
	mustCLI(t, base, "new", session, "--detach")
	mustCLI(t, base, "start-agent", "claude", "-s", session, "--name", "planner", "--cwd", base, "--ready-timeout", "20000", "--", "--model", "sonnet")
	var claudeArgv []byte
	waitUntil(t, "claude writes its argv", 10*time.Second, func() (bool, string) {
		claudeArgv, _ = os.ReadFile(argvFile)
		return len(claudeArgv) > 0, string(claudeArgv)
	})
	if got := string(claudeArgv); strings.Contains(got, "--allowedTools") || strings.Contains(got, "tuios") {
		t.Errorf("claude started with %q, want no rule", got)
	}
	id := startFakeAgy(t, base, session, "builder")
	if args := strings.Join(agyNotes(base, "args", id), " "); strings.Contains(args, "--settings") || strings.Contains(args, "tuios") {
		t.Errorf("the agent started with %s, want no rule", args)
	}
	mustCLI(t, base, "send-agent-message", "-s", session, "-w", id, "Hello there.")
	if got := waitAgyGot(t, base, id, 1, 30*time.Second); !strings.Contains(got[0], "│ Hello there.") {
		t.Errorf("the agent took %q", got[0])
	}
}
