package session

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/hooks"
)

const fakeIntegratedShell = `prompt() { printf '\033]133;A\007$ \033]133;B\007'; }
prompt
while IFS= read -r line; do
  printf '\033]133;C\007'
  sh -c "$line"
  rc=$?
  printf '\033]133;D;%s\007' "$rc"
  prompt
done`

func openFakeShell(t *testing.T, c *verbConn, name string) {
	t.Helper()
	cmd, _ := json.Marshal([]string{"sh", "-c", fakeIntegratedShell})
	result(t, c.call(t, fmt.Sprintf(`{"id":1,"verb":"new-window","params":{"session":"work","name":%q,"command":%s,"focus":false}}`, name, cmd)))
	waitForWindowField(t, c, name, "at_prompt", true)
}

func waitForWindowField(t *testing.T, c *verbConn, name, key string, want any) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second * testDeadlineScale)
	for {
		res := result(t, c.call(t, `{"id":1,"verb":"list-windows","params":{"session":"work"}}`))
		windows, _ := res["windows"].([]any)
		for _, w := range windows {
			m, _ := w.(map[string]any)
			if m["custom_name"] == name && m[key] == want {
				return m
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("window %q never reported %s=%v: %v", name, key, want, windows)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestRunRefusesARunningPane holds run to its one promise: it never types into
// a program that is running. The pane is busy with a command started by hand,
// so run refuses with not_at_prompt, names the command, and types nothing.
func TestRunRefusesARunningPane(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	openFakeShell(t, c, "build")

	result(t, c.call(t, `{"id":1,"verb":"send-text","params":{"session":"work","window":"build","text":"sleep 5\n"}}`))
	waitForWindowField(t, c, "build", "at_prompt", false)

	resp := c.call(t, `{"id":1,"verb":"run","params":{"session":"work","window":"build","command":"echo typed","timeout":2000}}`)
	if code := errCode(t, resp); code != ErrVerbNotAtPrompt {
		t.Fatalf("run on a busy pane: code %q, want %q (%v)", code, ErrVerbNotAtPrompt, resp)
	}
	res := result(t, c.call(t, `{"id":1,"verb":"capture-pane","params":{"session":"work","window":"build"}}`))
	if content, _ := res["content"].(string); containsLine(content, "echo typed") {
		t.Fatalf("run typed into a running command:\n%s", content)
	}
}

// TestRunOneAtATimeInAPane starts two runs in one pane at once. Both would
// pass the prompt check before either command starts, and the shell would read
// one line made of both. One run holds the pane, and the other is refused
// with not_at_prompt and types nothing.
func TestRunOneAtATimeInAPane(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	openFakeShell(t, c, "build")

	commands := []string{"echo first", "echo second"}
	resps := make(chan map[string]any, len(commands))
	start := make(chan struct{})
	for _, cmd := range commands {
		conn := dialVerb(t, sp)
		go func() {
			<-start
			_ = conn.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			_, _ = fmt.Fprintf(conn.conn, `{"id":1,"verb":"run","params":{"session":"work","window":"build","command":%q,"timeout":8000}}`+"\n", cmd)
			_ = conn.conn.SetReadDeadline(time.Now().Add(15 * time.Second))
			line, err := conn.r.ReadBytes('\n')
			if err != nil {
				resps <- map[string]any{"read_error": err.Error()}
				return
			}
			var resp map[string]any
			_ = json.Unmarshal(line, &resp)
			resps <- resp
		}()
	}
	close(start)

	var ok, refused []map[string]any
	for range commands {
		resp := <-resps
		if e, _ := resp["error"].(map[string]any); e != nil {
			if e["code"] != ErrVerbNotAtPrompt {
				t.Fatalf("the refused run: %v, want %q", resp, ErrVerbNotAtPrompt)
			}
			refused = append(refused, resp)
			continue
		}
		ok = append(ok, result(t, resp))
	}
	if len(ok) != 1 || len(refused) != 1 {
		t.Fatalf("two runs at once: %d ran and %d were refused, want one each (ran %v)", len(ok), len(refused), ok)
	}
	res := ok[0]
	want := map[string]string{"echo first": "first", "echo second": "second"}[res["cmdline"].(string)]
	if want == "" || res["output"] != want || res["command_seq"] != float64(1) {
		t.Fatalf("the run that held the pane = %v, want one command with its own output", res)
	}
}

// TestRunRejectsAMultiLineCommand keeps a command to one line. A newline
// typed at a prompt is Enter, so a second line would run as a second command
// the result says nothing about.
func TestRunRejectsAMultiLineCommand(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	resp := c.call(t, `{"id":1,"verb":"run","params":{"session":"work","command":"make\nrm -rf x"}}`)
	if code := errCode(t, resp); code != ErrVerbInvalidParams {
		t.Fatalf("multi-line command: code %q, want %q", code, ErrVerbInvalidParams)
	}
}

func containsLine(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// TestRunReturnsExitCodeAndOutput is the verb end to end: it types at the
// prompt, waits for the shell to say the command finished, and hands back the
// status and exactly what the command printed. The same facts then show in
// list-windows, in capture-pane's last-command-output, in a wait-for that
// started after the command finished, and in the after-command-finished hook.
func TestRunReturnsExitCodeAndOutput(t *testing.T) {
	d, sp, rec := startHookDaemon(t, hooks.AfterCommandFinished)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	openFakeShell(t, c, "build")

	res := result(t, c.call(t, `{"id":1,"verb":"run","params":{"session":"work","window":"build","command":"echo hello; echo world; exit 3","timeout":8000}}`))
	if res["type"] != "command_result" || res["exit_code"] != float64(3) {
		t.Fatalf("run = %v, want command_result with exit_code 3", res)
	}
	if res["output"] != "hello\nworld" {
		t.Fatalf("output = %q, want %q", res["output"], "hello\nworld")
	}
	if res["cmdline"] != "echo hello; echo world; exit 3" || res["command_seq"] != float64(1) {
		t.Fatalf("run = %v, want the command line and command_seq 1", res)
	}

	w := waitForWindowField(t, c, "build", "command_seq", float64(1))
	if w["at_prompt"] != true || w["last_exit_code"] != float64(3) || w["last_cmdline"] != "echo hello; echo world; exit 3" {
		t.Fatalf("list-windows entry = %v, want at_prompt, last_exit_code 3 and the command", w)
	}

	cap := result(t, c.call(t, `{"id":1,"verb":"capture-pane","params":{"session":"work","window":"build","source":"last-command-output"}}`))
	if cap["content"] != "hello\nworld" || cap["exit_code"] != float64(3) {
		t.Fatalf("capture last-command-output = %v, want the output and exit_code 3", cap)
	}

	wait := result(t, c.call(t, `{"id":1,"verb":"wait-for","params":{"condition":"command-finished","session":"work","window":"build","command_seq":0,"timeout":2000}}`))
	if wait["matched"] != true || wait["exit_code"] != float64(3) {
		t.Fatalf("wait-for command-finished = %v, want a match with exit_code 3", wait)
	}

	fired := rec.await(t, hooks.AfterCommandFinished, 1)
	if fired[0].ExitCode != "3" || fired[0].Command != "echo hello; echo world; exit 3" {
		t.Fatalf("hook context = %+v, want exit 3 and the command", fired[0])
	}
}

const promptOnlyShell = `prompt() { printf '\033]133;A\007$ \033]133;B\007'; }
prompt
while IFS= read -r line; do
  sh -c "$line"
  printf '\033]133;D;%s\007' "$?"
  prompt
done`

// TestRunRefusesAShellThatMarksOnlyPrompts covers a pane whose shell marks its
// prompts and not its commands. Before any command it looks like any other
// shell at a prompt, so the first run types. When the shell comes back to a
// prompt without marking the command, run says so at once rather than at the
// timeout, and after that the pane is refused before anything is typed.
func TestRunRefusesAShellThatMarksOnlyPrompts(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	cmd, _ := json.Marshal([]string{"sh", "-c", promptOnlyShell})
	result(t, c.call(t, fmt.Sprintf(`{"id":1,"verb":"new-window","params":{"session":"work","name":"old-bash","command":%s,"focus":false}}`, cmd)))
	waitForWindowField(t, c, "old-bash", "at_prompt", true)

	start := time.Now()
	resp := c.call(t, `{"id":1,"verb":"run","params":{"session":"work","window":"old-bash","command":"echo first","timeout":20000}}`)
	if code := errCode(t, resp); code != ErrVerbNoShellIntegration {
		t.Fatalf("run in a prompt-only pane: code %q, want %q (%v)", code, ErrVerbNoShellIntegration, resp)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("run took %v to notice the command was never marked, want well under its timeout", took)
	}

	w := waitForWindowField(t, c, "old-bash", "prompt_marks_only", true)
	if w["at_prompt"] != false || w["marks_commands"] != false {
		t.Fatalf("list-windows entry = %v, want at_prompt and marks_commands false", w)
	}
	resp = c.call(t, `{"id":1,"verb":"run","params":{"session":"work","window":"old-bash","command":"echo second","timeout":2000}}`)
	if code := errCode(t, resp); code != ErrVerbNoShellIntegration {
		t.Fatalf("a second run in a prompt-only pane: code %q, want %q (%v)", code, ErrVerbNoShellIntegration, resp)
	}
	res := result(t, c.call(t, `{"id":1,"verb":"capture-pane","params":{"session":"work","window":"old-bash"}}`))
	if content, _ := res["content"].(string); containsLine(content, "echo second") {
		t.Fatalf("run typed into a pane it knew does not mark commands:\n%s", content)
	}
}

// TestRunRefusesAPaneWithoutIntegration checks the pane that never marks a
// command: run cannot tell where one starts or ends there, so it types
// nothing and says why.
func TestRunRefusesAPaneWithoutIntegration(t *testing.T) {
	prev := runFirstPromptWait
	runFirstPromptWait = 200 * time.Millisecond
	t.Cleanup(func() { runFirstPromptWait = prev })

	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	result(t, c.call(t, `{"id":1,"verb":"new-window","params":{"session":"work","name":"plain","command":["cat"],"focus":false}}`))

	resp := c.call(t, `{"id":1,"verb":"run","params":{"session":"work","window":"plain","command":"echo typed","timeout":2000}}`)
	if code := errCode(t, resp); code != ErrVerbNoShellIntegration {
		t.Fatalf("run on a pane with no marks: code %q, want %q", code, ErrVerbNoShellIntegration)
	}
	resp = c.call(t, `{"id":1,"verb":"capture-pane","params":{"session":"work","window":"plain","source":"last-command-output"}}`)
	if code := errCode(t, resp); code != ErrVerbNoShellIntegration {
		t.Fatalf("last-command-output on a pane with no marks: code %q, want %q", code, ErrVerbNoShellIntegration)
	}
}

func TestRunLeavesPendingInputAlone(t *testing.T) {
	const prompt = "\r\n\x1b]133;A\a$ \x1b]133;B\a"
	for _, tc := range []struct {
		name, screen string
		keys         []string
		refuse       bool
	}{
		{"draft", prompt + "echo d; ", nil, true},
		{"cursor at start", prompt + "echo d; \r\x1b[2C", nil, true},
		{"leading space", prompt + " echo d\r\x1b[2C", nil, true},
		{"wrapped", prompt + "echo d\r\n", nil, true},
		{"escape", prompt, []string{"\x1b"}, true},
		{"partial arrow", prompt, []string{"\x1b[", "1;"}, true},
		{"left", prompt, []string{"\x1b", "[D"}, false},
		{"cancel", prompt, []string{"\x1b", "\x03"}, false},
		{"erase", prompt + "ab\b\b\x1b[K", []string{"ab", "\x15"}, false},
		{"missing mark", "\r\n\x1b]133;A\a$ ", nil, false},
		{"right prompt", prompt + "\x1b[999G\x1b[5Dright\r\x1b[2C", nil, false},
		{"fish suggestion", prompt + "\x1b[90mecho d\x1b[m\r\x1b[2C", nil, false},
		{"zsh suggestion", prompt + "\x1b[38;5;244mecho d\x1b[m\r\x1b[2C", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			sess := makeSessionWithWindow(t, d, "work")
			c := dialVerb(t, sp)
			openFakeShell(t, c, "build")
			w := waitForWindowField(t, c, "build", "at_prompt", true)
			p := sess.GetPTY(w["pty_id"].(string))
			for _, keys := range tc.keys {
				p.noteLine([]byte(keys))
			}
			p.terminalMu.Lock()
			_, err := p.terminal.Write([]byte(tc.screen))
			p.terminalMu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			before := p.typedSeq.Load()
			resp := c.call(t, `{"id":1,"verb":"run","params":{"session":"work","window":"build","command":"echo probe","timeout":2000}}`)
			if tc.refuse {
				if errCode(t, resp) != ErrVerbNotAtPrompt || p.typedSeq.Load() != before {
					t.Fatalf("want not_at_prompt without a write, got %v", resp)
				}
			} else if got := result(t, resp); got["output"] != "probe" || got["exit_code"] != float64(0) {
				t.Fatalf("want probe and status 0, got %v", got)
			}
		})
	}
}
