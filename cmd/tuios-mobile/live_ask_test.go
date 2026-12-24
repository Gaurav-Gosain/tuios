package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const liveForm = `#!/bin/sh
stty raw -echo
printf '\033[2J\033[H'
sed 's/$/\r/' "$1"
k=$(dd bs=1 count=1 2>/dev/null)
printf '%s' "$k" > "$2"
stty sane
printf '\033[2J\033[H'
`

const liveFormText = `❯ Ask me which color to use.
──────────────────────────────────────────────
 ☐ Color

Which color for the test?

❯ 1. Red
  2. Green
  3. Blue
  4. Type something.
──────────────────────────────────────────────
  5. Chat about this

Enter to select · ↑/↓ to navigate · Esc to cancel
`

type liveAsked struct {
	out  bytes.Buffer
	done chan error
}

func (l *live) asks(stdin string, args ...string) *liveAsked {
	l.t.Helper()
	cmd := exec.Command(l.bin, args...)
	cmd.Env, cmd.Dir, cmd.Stdin = l.env, l.base, strings.NewReader(stdin)
	h := &liveAsked{done: make(chan error, 1)}
	cmd.Stdout, cmd.Stderr = &h.out, &h.out
	if err := cmd.Start(); err != nil {
		l.t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		h.done <- cmd.Wait()
		close(ended)
	}()
	l.t.Cleanup(func() {
		if l.t.Failed() {
			select {
			case <-ended:
				l.t.Logf("%s ended with %q", args[0], h.out.String())
			default:
				l.t.Logf("%s waits still", args[0])
			}
			l.t.Logf("the items are %+v", l.state().Items)
		}
		_ = cmd.Process.Kill()
		<-ended
	})
	return h
}

func (l *live) wantsToRun(window, command string) *liveAsked {
	l.t.Helper()
	return l.asks(fmt.Sprintf(`{"hook_event_name":"PermissionRequest","session_id":"s1","tool_name":"Bash","tool_input":{"command":%q}}`, command),
		"agent-hook", "claude-code", "-s", liveSession, "-w", window)
}

func (l *live) got(h *liveAsked, want string) {
	l.t.Helper()
	start := time.Now()
	l.until("the agent gets "+want, func() bool {
		select {
		case err := <-h.done:
			if err != nil || !strings.Contains(h.out.String(), want) {
				l.t.Fatalf("the agent got %q and %v, want %s", h.out.String(), err, want)
			}
			return true
		default:
			return false
		}
	})
	l.t.Logf("the agent got %s %d ms after the tap", want, time.Since(start).Milliseconds())
}

func (l *live) tapped(name string) {
	l.t.Helper()
	l.until(name+" can be tapped", func() bool { i, ok := l.tt.AccessNamed(name); return ok && !i.Disabled })
	l.rest()
	if err := l.tt.Click(name); err != nil {
		l.shot("failed")
		l.t.Fatalf("%v. The screen: %q", err, l.tt.Texts())
	}
	l.draw()
}

func (l *live) reads(part string) {
	l.t.Helper()
	start := time.Now()
	l.until(part+" shows", func() bool { return strings.Contains(strings.Join(l.tt.Texts(), "\n"), part) })
	l.t.Logf("%q shows after %d ms", part, time.Since(start).Milliseconds())
}

func (l *live) gone(part string) {
	l.t.Helper()
	l.until(part+" goes", func() bool { return !strings.Contains(strings.Join(l.tt.Texts(), "\n"), part) })
}

// TestLiveQuestions answers the questions of agents on a real daemon by touch:
// on Home, on the page of a question and over the terminal. The waiting program
// gets each answer.
func TestLiveQuestions(t *testing.T) {
	for name, size := range map[string][2]float32{"phone": {393, 852}, "tablet": {1180, 820}} {
		t.Run(name, func(t *testing.T) {
			l := startLive(t, size[0], size[1])
			ws, err := l.b.Windows(l.machine, liveSession)
			if err != nil || len(ws) == 0 {
				t.Fatalf("no pane: %v", err)
			}
			w := ws[0].ID
			tablet := name == "tablet"

			h := l.wantsToRun(w, "ls docs")
			l.reads("ls docs")
			l.shot("home")
			if tablet {
				l.shot("page")
			}
			l.tapped("Allow once")
			l.got(h, `"behavior":"allow"`)
			l.gone("ls docs")

			h = l.wantsToRun(w, "ls secret")
			l.reads("ls secret")
			l.tapped("Reject")
			l.got(h, `"behavior":"deny"`)
			l.gone("ls secret")

			h = l.wantsToRun(w, "rm -rf build/")
			l.reads("rm -rf build/")
			if !tablet {
				l.tapped("Review")
			}
			l.tapped("Allow once")
			l.rest()
			select {
			case <-h.done:
				t.Fatalf("one touch allowed a risky command: %s", h.out.String())
			default:
			}
			l.shot("risk")
			l.tapped("Press again to allow")
			l.got(h, `"behavior":"allow"`)
			l.gone("rm -rf build/")

			h = l.asks("", "ask-human", "-s", liveSession, "-w", w, "--timeout", "60000", "Deploy to staging?", "-o", "yes", "-o", "no")
			l.reads("Deploy to staging?")
			l.shot("human")
			l.tapped("yes")
			l.got(h, "yes")
			l.gone("Deploy to staging?")

			script, form, key := filepath.Join(l.base, "form.sh"), filepath.Join(l.base, "form.txt"), filepath.Join(l.base, "key")
			for file, text := range map[string]string{script: liveForm, form: liveFormText} {
				if err := os.WriteFile(file, []byte(text), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			l.must("send-text", "-s", liveSession, "-w", w, "sh "+script+" "+form+" "+key+"\n")
			l.until("the form shows in the pane", func() bool {
				out, err := l.cli("capture-pane", "-s", liveSession, "-w", w)
				return err == nil && strings.Contains(out, "Chat about this")
			})
			h = l.asks(`{"hook_event_name":"PermissionRequest","session_id":"s1","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which color for the test?","header":"Color","multiSelect":false,"options":[{"label":"Red","description":""},{"label":"Green","description":""},{"label":"Blue","description":""}]}]}}`,
				"agent-hook", "claude-code", "-s", liveSession, "-w", w)
			l.reads("Which color for the test?")
			if !tablet {
				l.tapped("Answer")
			}
			l.reads("Green")
			l.reads("Which color for the test?")
			l.gone("to navigate")
			l.shot("choice")
			l.tapped("Green")
			l.until("the form gets the key 2", func() bool { b, _ := os.ReadFile(key); return string(b) == "2" })
			l.gone("Which color for the test?")

			if !tablet {
				l.tapped("Back")
			}
			l.tapped("Terminal")
			other := l.newPane("other", 0)
			l.rest()
			l.shot("terminal-before")
			h = l.wantsToRun(w, "make over")
			l.reads("make over")
			l.shot("terminal")
			next := l.wantsToRun(other, "make next")
			l.rest()
			l.tapped("Allow once")
			l.got(h, `"behavior":"allow"`)
			l.reads("make next")
			l.shot("terminal-next")
			l.tapped("Allow once")
			l.got(next, `"behavior":"allow"`)
			l.gone("make next")

			h = l.asks("", "ask-human", "-s", liveSession, "-w", w, "--timeout", "60000", "Answer on the desk?", "-o", "yes", "-o", "no")
			l.reads("Answer on the desk?")
			desk := l.state().Items[0]
			if err := l.b.AnswerAsk(l.machine, desk, "no"); err != nil {
				t.Fatal(err)
			}
			l.got(h, "no")
			l.gone("Answer on the desk?")
			l.rest()
			l.shot("after")
		})
	}
}
