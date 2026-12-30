package session

import (
	"os/exec"
	"testing"
	"time"
)

func TestRunDoesNotClaimAnEarlierLine(t *testing.T) {
	d, sp := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	const slowShell = `stty -echo
printf '\033]133;A\007$ \033]133;B\007'
while IFS= read -r line; do
  sleep 0.3
  printf '%s\r\n\033]133;C\007' "$line"
  sh -c "$line"
  printf '\033]133;D;0\007'
  sleep 0.2
  printf '\033]133;A\007$ \033]133;B\007'
done`
	result(t, callP(c, t, "new-window", map[string]any{"session": "work", "name": "lag", "command": []string{"sh", "-c", slowShell}}))
	w := waitForWindowField(t, c, "lag", "at_prompt", true)
	p := s.GetPTY(w["pty_id"].(string))
	if _, err := p.Write([]byte("echo typed\r")); err != nil {
		t.Fatal(err)
	}
	before := p.typedSeq.Load()
	run := func() map[string]any {
		return callP(c, t, "run", map[string]any{"session": "work", "window": "lag", "command": "echo probe", "timeout": 3000})
	}
	resp := run()
	if p.typedSeq.Load() != before || errCode(t, resp) != ErrVerbNotAtPrompt {
		t.Fatalf("the previous Enter has no command mark yet: %v", resp)
	}
	eventually(t, "the previous command finishes", 3*time.Second, func() bool { return p.ShellFacts().CommandSeq == 1 })
	if got := result(t, run()); got["output"] != "probe" || got["command_seq"] != float64(2) {
		t.Fatalf("wrong command result: %v", got)
	}
}

func TestRunWhileFishPaintsTheNextPrompt(t *testing.T) {
	fish, err := exec.LookPath("fish")
	if err != nil {
		t.Skip("fish is not installed")
	}
	if err := exec.Command(fish, "--no-config", "-c", "test (string split . $version)[1] -ge 4").Run(); err != nil {
		t.Skip("the prompt marks require fish 4 or later")
	}
	d, sp := startTestDaemon(t)
	s := makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)
	command := []string{fish, "--no-config", "-i", "-C", "function fish_prompt; sleep 0.45; echo -n '> '; end"}
	result(t, callP(c, t, "new-window", map[string]any{"session": "work", "name": "fish", "command": command}))
	w := waitForWindowField(t, c, "fish", "at_prompt", true)
	p := s.GetPTY(w["pty_id"].(string))
	run := func(line string) map[string]any {
		return callP(c, t, "run", map[string]any{"session": "work", "window": "fish", "command": line, "timeout": 4000})
	}
	if got := result(t, run("echo first")); got["output"] != "first" {
		t.Fatalf("first run: %v", got)
	}
	if _, err := p.Write([]byte("echo typed\r")); err != nil {
		t.Fatal(err)
	}
	before := p.typedSeq.Load()
	resp := run("echo probe")
	if _, refused := resp["error"]; refused {
		if errCode(t, resp) != ErrVerbNotAtPrompt || p.typedSeq.Load() != before {
			t.Fatalf("refused after typing: %v", resp)
		}
		eventually(t, "fish accepts the typed command", 4*time.Second, func() bool { return p.ShellFacts().CommandSeq == 2 })
		resp = run("echo probe")
	}
	if got := result(t, resp); got["output"] != "probe" || got["command_seq"] != float64(3) {
		t.Fatalf("wrong probe: %v", got)
	}
	if got := result(t, run("echo next")); got["output"] != "next" || got["command_seq"] != float64(4) {
		t.Fatalf("joined commands: %v", got)
	}
	if _, err := p.Write([]byte("echo draft; ")); err != nil {
		t.Fatal(err)
	}
	before = p.typedSeq.Load()
	time.Sleep(75 * time.Millisecond)
	resp = run("echo probe")
	if p.typedSeq.Load() != before || errCode(t, resp) != ErrVerbNotAtPrompt {
		t.Fatalf("wrote to a draft before fish displayed it: %v", resp)
	}
}
