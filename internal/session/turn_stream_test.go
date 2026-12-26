package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func TestControlStreamingProtocolTurn(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	sess, _, window := twoWindowSession(t, d, "proof")
	dir := t.TempDir()
	script := "stty raw -echo\nprintf '\\033[?2004h\\033[2J\\033[Hpartial reply'\ncat > got; :\n"
	if err := os.WriteFile(filepath.Join(dir, "agent-proto"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	d.markProtocolPane(window, "codex")
	defer d.unmarkProtocolPane(window)
	runInPane(t, d, sess, window, "cd "+dir+" && exec /bin/bash agent-proto")
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, window))
	eventually(t, "the agent starts writing", 3*time.Second, func() bool {
		info, ok := d.foregroundResolver(sess)(pty.ID)
		return ok && len(info.argv) == 2 && info.argv[1] == "agent-proto" && strings.Contains(string(pty.CaptureContent(true, false)), "partial reply")
	})
	if _, _, err := sess.ApplyAgentReport(window, AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}
	c := dialVerb(t, sp)
	args := map[string]any{"session": "proof", "window": window}
	for _, verb := range []string{"stop-turn", "steer-agent"} {
		if verb == "steer-agent" {
			args["text"] = "no draft"
		}
		if resp := callP(c, t, verb, args); resp["error"] == nil {
			t.Errorf("%s sent input to a pane without markers", verb)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "got")); len(data) > 0 {
		t.Fatalf("old parser received %q", data)
	}
	delete(args, "text")
	info, ok := d.foregroundResolver(sess)(pty.ID)
	if !ok {
		t.Fatal("missing foreground process")
	}
	d.noteProtocolTurn(window, &agentproto.TurnRecord{Key: "active", Controls: []string{"stop-turn", "steer-agent"}}, info.pid)
	args["text"] = "new direction"
	result(t, callP(c, t, "steer-agent", args))
	delete(args, "text")
	want := string(agentproto.TurnInput("active", "new direction")) + string(agentproto.TurnInput("active", ""))
	go func() {
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			data, _ := os.ReadFile(filepath.Join(dir, "got"))
			if string(data) == want {
				d.noteProtocolTurn(window, &agentproto.TurnRecord{Key: "next", Controls: []string{"stop-turn", "steer-agent"}}, info.pid)
				d.noteProtocolTurn(window, &agentproto.TurnRecord{Key: "active", Stop: agentproto.StopCancelled}, info.pid)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if got := result(t, callP(c, t, "stop-turn", args)); got["status"] != "stopped" {
		t.Fatal(got)
	}
	args["text"] = "new direction"
	eventually(t, "both requests reach the running turn", time.Second, func() bool {
		data, _ := os.ReadFile(filepath.Join(dir, "got"))
		return string(data) == want
	})
	paintPane(t, pty, "> draft")
	mustRefuse(t, callP(c, t, "steer-agent", args), ErrVerbAgentBlocked, "a visible draft")
	paintPane(t, pty, "answer> press a number")
	delete(args, "text")
	mustRefuse(t, callP(c, t, "stop-turn", args), ErrVerbAgentBlocked, "a question")
}
