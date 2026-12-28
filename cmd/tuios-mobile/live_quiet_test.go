package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestLiveQuietLink: while agents work and nobody looks at the app, the link
// carries what the agents do and not what their panes print. Each pane comes
// back with the app. TUIOS_QUIET is the time to measure each part.
func TestLiveQuietLink(t *testing.T) {
	l := startLive(t, 393, 852)
	span := 5 * time.Second
	if d, err := time.ParseDuration(os.Getenv("TUIOS_QUIET")); err == nil {
		span = d
	}
	ws, err := l.b.Windows(l.machine, liveSession)
	if err != nil || len(ws) == 0 {
		t.Fatalf("no pane: %v", err)
	}
	window := ws[0].ID
	p := l.b.OpenPane(l.machine, liveSession, window, func() {})
	defer p.Close()
	l.until("the pane shows", func() bool { return p.Err() == "" })
	p.Send([]byte("i=0; while :; do i=$((i+1)); echo line $i of a long build; sleep 0.05; done\n"))
	step := func(n int) {
		t.Helper()
		cmd := exec.Command(l.bin, "agent-hook", "claude-code", "-s", liveSession, "-w", window)
		cmd.Env, cmd.Dir = l.env, l.base
		cmd.Stdin = strings.NewReader(fmt.Sprintf(`{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Bash","tool_input":{"command":"make step%d"}}`, n))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("the hook: %v\n%s", err, out)
		}
	}
	doing := func() string {
		for _, m := range l.b.Snapshot().Machines {
			for _, ag := range m.State.Agents {
				now, _ := ag.Meta["now"].(string)
				return now
			}
		}
		return ""
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := l.cli("list-agents", "-s", liveSession, "--json")
			t.Logf("the app: %q, the machine: %s", doing(), out)
		}
	})
	n := 0
	measure := func(what string, steps int) (packets int) {
		t.Helper()
		l.traffic.take()
		start := time.Now()
		for i := range steps {
			time.Sleep(time.Until(start.Add(time.Duration(i) * span / time.Duration(steps))))
			n++
			step(n)
			l.until("the step arrives", func() bool { return doing() == fmt.Sprintf("Bash: make step%d", n) })
		}
		time.Sleep(time.Until(start.Add(span)))
		packets, bytes, wakes := l.traffic.take()
		t.Logf("%-32s %6d packets %8d bytes %3d wakeups in %v", what, packets, bytes, wakes, span)
		return packets
	}
	step(0)
	front := measure("the pane on the screen", 0)
	l.b.Hold(true)
	l.b.mu.Lock()
	l.b.away = true
	l.b.mu.Unlock()
	l.b.pause()
	l.until("the quiet link is ready", func() bool { ms := l.b.Snapshot().Machines; return len(ms) == 1 && ms[0].State.Fresh() })
	time.Sleep(time.Second)
	quiet := measure("away, 2 steps of the agent", 2)
	measure("away, nothing happens", 0)
	if quiet*3 > front {
		t.Errorf("the quiet link carries %d packets, and the open pane %d", quiet, front)
	}
	l.b.SetAway(false)
	l.until("the pane is back", func() bool { return p.Err() == "" })
	at := time.Now()
	l.until("the pane goes on", func() bool {
		packets, _, _ := l.traffic.take()
		return packets > 0 && time.Since(at) > 300*time.Millisecond
	})
	l.b.Hold(false)
}
