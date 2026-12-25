package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const crashingClaude = `#!/bin/sh
here=${0%/*}
echo "started $*"
echo "$*" >> "$here/starts"
case " $* " in
*" --resume "*) sleep 600 ;;
esac
while [ ! -f "$here/crash" ]; do sleep .05; done
kill -KILL $$
`

type endedCrew struct {
	*childBoundsFixture
	mem, bin string
}

func newEndedCrew(t *testing.T, config string, names ...string) *endedCrew {
	t.Helper()
	mem := filepath.Join(t.TempDir(), "meminfo")
	t.Setenv("TUIOS_MEMINFO", mem)
	c := &endedCrew{mem: mem}
	c.memory(t, 32)
	c.childBoundsFixture = newChildBoundsFixture(t, config, nil)
	c.bin = filepath.Join(c.base, "bin")
	if err := os.Remove(filepath.Join(c.bin, "claude")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.bin, "claude"), []byte(crashingClaude), 0o755); err != nil { //nolint:gosec // a pane runs it
		t.Fatal(err)
	}
	mustCLI(t, c.base, "new", "e2e-home", "--detach")
	for _, name := range names {
		_, _ = tuiosCLI(t, c.base, "start-agent", "claude", "-s", c.sess, "--name", name, "--parent", c.lead, "--cwd", c.base, "--ready-timeout", "500", "--", "--model", "sonnet", "--add-dir", c.notes(name))
		mustCLI(t, c.base, "set-agent-state", "-s", c.sess, "-w", name, "working", "--harness", "claude-code", "--agent-session-id", "conv-"+name)
		c.starts(t, "the first start of "+name, c.options(name))
	}
	return c
}

func (c *endedCrew) options(name string) string {
	return "--model sonnet --add-dir " + c.notes(name)
}

func (c *endedCrew) notes(name string) string { return filepath.Join(c.base, "notes of "+name) }

func (c *endedCrew) memory(t *testing.T, gib int) {
	t.Helper()
	text := fmt.Sprintf("MemTotal: %d kB\nMemAvailable: %d kB\n", 64<<20, gib<<20)
	if err := os.WriteFile(c.mem+".new", []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(c.mem+".new", c.mem); err != nil {
		t.Fatal(err)
	}
}

func (c *endedCrew) crash(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.bin, "crash"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (c *endedCrew) started() string {
	b, _ := os.ReadFile(filepath.Join(c.bin, "starts"))
	return string(b)
}

func (c *endedCrew) starts(t *testing.T, what, want string) {
	t.Helper()
	waitUntil(t, what, 30*time.Second, func() (bool, string) { return strings.Contains(c.started(), want), c.started() })
}

func (c *endedCrew) waitMail(t *testing.T, names ...string) string {
	t.Helper()
	var mail string
	waitUntil(t, "the lead has the mail", 15*time.Second, func() (bool, string) {
		mail = c.mailOf(c.lead)
		for _, name := range names {
			if !strings.Contains(mail, name) {
				return false, mail
			}
		}
		return true, mail
	})
	return mail
}

// TestALiveUpgradeKeepsTheOptionsOfAnAgent: the new daemon does not take the
// swap for the end of a worker, and it still knows the options the old daemon
// gave the worker. A resume that waits for memory goes on after a second upgrade.
func TestALiveUpgradeKeepsTheOptionsOfAnAgent(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	c := newEndedCrew(t, "", "docs")
	if _, out, err := daemonUpgrade(t, c.base, copyTuios(t)); err != nil {
		t.Fatalf("upgrade: %v\n%s", err, out)
	}
	pause(t, "a wrong message would come in this time", 2*time.Second)
	if mail := c.mailOf(c.lead); strings.Contains(mail, "ended") {
		t.Fatalf("ASSERTION: the upgrade reads as an end:\n%s", mail)
	}
	c.crash(t)
	c.waitMail(t, "docs", "resume-agent")
	c.memory(t, 1)
	if out := mustCLI(t, c.base, "resume-agent", "-s", c.sess, "-w", "docs"); !strings.Contains(out, "emory") {
		t.Fatalf("ASSERTION: the resume does not wait for memory:\n%s", out)
	}
	if _, out, err := daemonUpgrade(t, c.base, copyTuios(t)); err != nil {
		t.Fatalf("second upgrade: %v\n%s", err, out)
	}
	if strings.Contains(c.started(), "--resume conv-docs") {
		t.Fatalf("ASSERTION: docs started while memory was low:\n%s", c.started())
	}
	c.memory(t, 32)
	c.starts(t, "docs starts again", "--resume conv-docs "+c.options("docs"))
}

// TestALeadHearsThatItsAgentsDied: three workers of a lead are killed at the
// same time. The lead gets one message with each worker, the reason and the
// exact command. The person gets one row, resumes one worker while memory is
// low, and it starts only after memory is free. Then one key resumes the rest.
// Each worker starts with the options of its first start.
//
// How this could pass wrongly, written down first:
//   - The mail could come from the state of the panes alone. It must hold the
//     signal and the resume command of each worker.
//   - The wait could be a slow start. The worker has not started a pause after
//     the row says that it waits.
//   - The options could be read from the offer. The fake writes what it got.
//
// Negative controls (NEGATIVE_CONTROLS.md, An agent that died).
func TestALeadHearsThatItsAgentsDied(t *testing.T) {
	names := []string{"docs", "parser", "tests"}
	c := newEndedCrew(t, "", names...)
	c.crash(t)
	mail := c.waitMail(t, names...)
	pause(t, "a second message would come in this time", 2*time.Second)
	mail = c.mailOf(c.lead)
	for _, name := range names {
		if strings.Count(mail, "resume-agent -s "+c.sess+" -w ") != len(names) || !strings.Contains(mail, "signal 9") {
			t.Fatalf("ASSERTION: the message has no reason or no command for each worker:\n%s", mail)
		}
		if strings.Contains(c.started(), "--resume conv-"+name) {
			t.Fatalf("ASSERTION: %s started again by itself:\n%s", name, c.started())
		}
	}
	if n := strings.Count(mail, "of your agents ended"); n != 1 {
		t.Fatalf("ASSERTION: the lead has %d messages, want one:\n%s", n, mail)
	}
	if err := os.WriteFile(filepath.Join(artifactDir(t), "mail.txt"), []byte(mail), 0o644); err != nil {
		t.Fatal(err)
	}

	term := attachHome(t, c.base, 160, 45)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "one row for the three", "3 agents ended")
	waitText(t, term, "the key for all of them", "Resume all")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "ended")

	c.memory(t, 1)
	sendKeys(t, term, "1")
	waitText(t, term, "the first one waits", "Waits for memory")
	pause(t, "a resume that does not wait would start in this time", 3*time.Second)
	if strings.Contains(c.started(), "--resume") {
		t.Fatalf("ASSERTION: a worker started while memory was low:\n%s", c.started())
	}
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "waits")
	c.memory(t, 32)
	c.starts(t, "docs starts when memory is free", "--resume conv-docs "+c.options("docs"))
	waitText(t, term, "the row counts the rest", "2 agents ended")
	if got := c.started(); strings.Contains(got, "--resume conv-parser") || strings.Contains(got, "--resume conv-tests") {
		t.Fatalf("ASSERTION: the key for one worker resumed more:\n%s", got)
	}
	sendKeys(t, term, "y")
	c.starts(t, "parser starts", "--resume conv-parser "+c.options("parser"))
	c.starts(t, "tests starts", "--resume conv-tests "+c.options("tests"))
	waitUntil(t, "no offer is left", 15*time.Second, func() (bool, string) {
		out := mustCLI(t, c.base, "list-attention", "-s", c.sess, "--json")
		return !strings.Contains(out, "resume-agent") && !strings.Contains(out, "conv-"), out
	})
}

// TestACrashedDaemonBringsTheCrewBack: SIGKILL ends the daemon with three
// agents in it, one of them Codex over its app-server. The next daemon starts
// none by itself. The Inbox has one row for the three. One command says that
// all wait while memory is low. A second SIGKILL keeps the rows and the wait. Then they start one after another with no second command, each
// once, with its own conversation and options.
//
// How this could pass wrongly, written down first:
//   - The agents could have lived through the crash. The record of starts is
//     empty after the crash, and each start must be in it.
//   - The command could print the plan only. The stand-ins write what they got.
//
// Negative controls (NEGATIVE_CONTROLS.md, An agent that died).
func TestACrashedDaemonBringsTheCrewBack(t *testing.T) {
	requireReal(t, "kills a daemon process")
	c := newEndedCrew(t, "", "docs", "parser")
	if err := os.WriteFile(filepath.Join(c.bin, "codex"), []byte(crashingCodex), 0o755); err != nil { //nolint:gosec // a pane runs it
		t.Fatal(err)
	}
	mustCLI(t, c.base, "start-agent", "codex", "--protocol", "codex", "-s", c.sess, "--name", "cx", "--parent", c.lead, "--cwd", c.base, "--prompt", "hello there", "--", "-c", "model_reasoning_effort=high")
	waitCapture(t, c.base, c.sess, "cx", "you  hello there", "turn finished")
	waitUntil(t, "both sessions and the three conversations are saved", 30*time.Second, func() (bool, string) {
		files, _ := filepath.Glob(filepath.Join(xdgDir(c.base, "XDG_STATE_HOME"), "tuios", "sessions", "*.json"))
		saved := ""
		for _, f := range files {
			b, _ := os.ReadFile(f)
			saved += string(b)
		}
		for _, want := range []string{"e2e-home", "conv-docs", "conv-parser", "th-77"} {
			if !strings.Contains(saved, want) {
				return false, "no " + want + " in " + strings.Join(files, " ")
			}
		}
		return true, ""
	})
	pid := helloImage(t, c.base).PID
	killNine(t, c.base, pid)
	if err := os.WriteFile(filepath.Join(c.bin, "starts"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	startHandoffDaemon(t, c.base)

	term := attachHome(t, c.base, 160, 45)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "one row for the three", "3 agents ended")
	waitText(t, term, "the key for all of them", "Resume all")
	savePNG(t, term.Screen(), hostPalette(t, ""), artifactDir(t), "crashed")

	want := map[string]string{
		"cx":     "codex app-server -c model_reasoning_effort=high",
		"docs":   "--resume conv-docs " + c.options("docs"),
		"parser": "--resume conv-parser " + c.options("parser"),
	}
	dry := mustCLI(t, c.base, "resume-agent", "--all", "--dry-run")
	if n := strings.Count(dry, " resumes with: "); n != len(want) || !strings.Contains(dry, "crew: docs resumes with: claude --resume conv-docs") {
		t.Fatalf("ASSERTION: the dry run names %d agents:\n%s", n, dry)
	}
	c.memory(t, 1)
	out := mustCLI(t, c.base, "resume-agent", "--all")
	if n := strings.Count(out, " waits for memory.\n"); n != len(want) || !strings.Contains(out, "Memory is low") {
		t.Fatalf("ASSERTION: %d agents wait for memory:\n%s", n, out)
	}
	if err := os.WriteFile(filepath.Join(artifactDir(t), "resume-all.txt"), []byte(dry+out), 0o644); err != nil {
		t.Fatal(err)
	}
	pause(t, "a resume that does not wait would start in this time", 3*time.Second)
	if got := c.started(); got != "" {
		t.Fatalf("ASSERTION: an agent started by itself or while memory was low:\n%s", got)
	}
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
	threeWait := func(what string) {
		t.Helper()
		waitUntil(t, what, 15*time.Second, func() (bool, string) {
			out := mustCLI(t, c.base, "list-attention", "--json")
			return strings.Count(strings.ReplaceAll(out, " ", ""), `"waits_for":"memory"`) == len(want), out
		})
	}
	threeWait("three agents wait")
	waitUntil(t, "the rows that wait are saved", 15*time.Second, func() (bool, string) {
		b, _ := os.ReadFile(filepath.Join(xdgDir(c.base, "XDG_STATE_HOME"), "tuios", "sessions", "attention", "items.json"))
		return strings.Count(strings.ReplaceAll(string(b), " ", ""), `"waits_for":"memory"`) == len(want), string(b)
	})
	killNine(t, c.base, helloImage(t, c.base).PID)
	startHandoffDaemon(t, c.base)
	threeWait("the three still wait after a second crash")
	if got := c.started(); got != "" {
		t.Fatalf("ASSERTION: an agent started while memory was low:\n%s", got)
	}
	c.memory(t, 32)
	at := -1
	for _, name := range []string{"cx", "docs", "parser"} {
		c.starts(t, name+" starts", want[name])
		if i := strings.Index(c.started(), want[name]); i < at {
			t.Fatalf("ASSERTION: %s started before the one ahead of it:\n%s", name, c.started())
		} else {
			at = i
		}
	}
	c.starts(t, "the same thread", `"threadId":"th-77"`)
	waitUntil(t, "no agent waits", 15*time.Second, func() (bool, string) {
		out := mustCLI(t, c.base, "resume-agent", "--all")
		return strings.Contains(out, "No agent waits for a resume."), out
	})
	for name, line := range want {
		if n := strings.Count(c.started(), line); n != 1 {
			t.Fatalf("ASSERTION: %s started %d times:\n%s", name, n, c.started())
		}
	}
}
