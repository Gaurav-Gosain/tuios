package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const standInKey = `#!/bin/sh
stty raw -echo
printf ready
dd bs=1 count=1 2>/dev/null > "$1"
stty sane
exec cat
`

type liveChat struct {
	*live
	path, window string
	n            int
}

func (c *liveChat) says(role string, content ...map[string]any) {
	c.t.Helper()
	c.n++
	line, err := json.Marshal(map[string]any{"type": role, "message": map[string]any{"role": role, "content": content}, "uuid": "u" + string(rune('a'+c.n)), "timestamp": time.Now().UTC().Format(time.RFC3339Nano)})
	if err != nil {
		c.t.Fatal(err)
	}
	f, err := os.OpenFile(c.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		c.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		c.t.Fatal(err)
	}
}

func (c *liveChat) hook(event string, more map[string]any) {
	c.t.Helper()
	p := map[string]any{"hook_event_name": event, "session_id": "s1", "transcript_path": c.path}
	for k, v := range more {
		p[k] = v
	}
	in, err := json.Marshal(p)
	if err != nil {
		c.t.Fatal(err)
	}
	h := c.asks(string(in), "agent-hook", "claude-code", "-s", liveSession, "-w", c.window)
	if err := <-h.done; err != nil {
		c.t.Fatalf("%s: %v: %s", event, err, h.out.String())
	}
	h.done <- nil
}

func chatText(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

func (c *liveChat) runs(id, command string) {
	c.says("assistant", map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": command}})
	c.hook("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}})
}

func (c *liveChat) ran(id, out string, failed bool) {
	c.says("user", map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": failed, "content": out})
}

func (c *liveChat) edits(id, file, was, is string) {
	c.says("assistant", map[string]any{"type": "tool_use", "id": id, "name": "Edit", "input": map[string]any{"file_path": file, "old_string": was, "new_string": is}})
	c.says("user", map[string]any{"type": "tool_result", "tool_use_id": id, "content": "The file is updated."})
}

// TestLiveConversation follows an agent on a real daemon: a step that runs, one
// that fails, a question, Stop, and the answer.
func TestLiveConversation(t *testing.T) {
	for name, size := range map[string][2]float32{"phone": {393, 852}, "tablet": {1180, 820}} {
		t.Run(name, func(t *testing.T) {
			l := startLive(t, size[0], size[1])
			c := &liveChat{live: l, window: l.newPane("refund", 0), path: filepath.Join(l.base, "home", ".claude", "projects", "demo", "s1.jsonl")}
			if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
				t.Fatal(err)
			}
			script, key := filepath.Join(l.base, "key.sh"), filepath.Join(l.base, "key")
			if err := os.WriteFile(script, []byte(standInKey), 0o700); err != nil {
				t.Fatal(err)
			}
			l.must("send-text", "-s", liveSession, "-w", c.window, "sh "+script+" "+key+"\n")
			c.says("user", chatText("Run the suite and fix what breaks."))
			c.hook("SessionStart", map[string]any{"source": "startup"})
			c.hook("UserPromptSubmit", map[string]any{"prompt": "Run the suite and fix what breaks."})

			row := ""
			l.until("the agent is listed", func() bool {
				for _, s := range l.tt.Texts() {
					if strings.HasPrefix(s, "refund,") {
						row = s
					}
				}
				return row != "" && strings.Contains(row, "Run the suite")
			})
			l.tapped(row)
			l.reads("Run the suite and fix what breaks.")

			c.runs("t1", "go test ./...")
			l.reads("Running all tests")
			l.shot("live")
			c.ran("t1", "Exit code 1\n--- FAIL: TestRefund (0.01s)\n    refund_test.go:41: got nil, want store\nFAIL\nFAIL\tapi/refund\t0.77s\nFAIL", true)
			l.reads("refund_test.go:41: got nil, want store")
			l.gone("Running all tests")
			l.shot("failed-step")

			c.edits("e1", "/work/pay.go", "\treturn store.Save(i)", "\treturn p.store.Save(i)")
			l.reads("pay.go")
			for _, s := range l.tt.Texts() {
				if strings.HasPrefix(s, "Changed pay.go,") {
					l.tapped(s)
				}
			}
			l.reads("p.store.Save")
			l.shot("change")

			later := "Run vet when the tests pass. " + strings.Repeat("Keep the names. ", 8)
			if err := l.tt.Focus("Add a message"); err != nil {
				t.Fatal(err)
			}
			l.tt.Type(later)
			l.tapped("Send")
			l.reads("1 message waits")
			l.tapped("1 message waits")
			var take string
			l.until("the app has the whole message", func() bool {
				for _, s := range l.tt.Texts() {
					if strings.HasPrefix(s, "Take back: ") {
						take = s
					}
				}
				return take != ""
			})
			l.shot("queue")
			l.tapped(take)
			l.gone("1 message waits")
			l.reads("Your text is in the message box.")

			h := l.wantsToRun(c.window, "make seed")
			l.reads("make seed")
			l.shot("question")
			l.tapped("Allow once")
			l.got(h, `"behavior":"allow"`)
			l.gone("Allow once")

			c.runs("t2", "go vet ./...")
			l.reads("Stop")
			l.tapped("Stop")
			l.until("the agent gets Escape", func() bool { b, _ := os.ReadFile(key); return string(b) == "\x1b" })
			c.ran("t2", "ok", false)
			c.says("assistant", chatText("Refund passes the store now."))
			c.hook("Stop", nil)
			l.reads("Refund passes the store now.")
			l.reads("Finished")
			l.gone("Stop")
			l.shot("answer")
		})
	}
}
