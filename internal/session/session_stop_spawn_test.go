package session

import (
	"bufio"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"
)

// TestAPaneIsNotStartedInAStoppedSession starts a pane in a session that
// kill-session has already stopped. A caller that looked the session up just
// before the kill still holds it, and Stop had closed every pane the session
// held by then, so a pane started afterwards had nothing left to close it:
// its shell ran until the daemon stopped.
//
// NEGATIVE CONTROL: with createPTY not looking at Session.stopped, CreatePTY
// succeeds and the session holds a pane after its Stop.
func TestAPaneIsNotStartedInAStoppedSession(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "gone")
	if err := d.manager.DeleteSession("gone"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	pty, err := sess.CreatePTY("late", 80, 24, nil)
	if err == nil {
		pid := pty.ShellPID()
		_ = pty.Close()
		t.Fatalf("a pane started in a stopped session (shell pid %d): nothing closes it until the daemon stops", pid)
	}
	if n := sess.PTYCount(); n != 0 {
		t.Fatalf("the stopped session holds %d panes, want none", n)
	}
}

// TestKillSessionLeavesNoPaneOfAWindowOpenedMeanwhile runs new-window against
// kill-session on one session. Whichever order the daemon meets them in, the
// session must hold no pane once both have answered.
//
// NEGATIVE CONTROL: with createPTY not looking at Session.stopped, a round
// ends with a pane in the killed session.
func TestKillSessionLeavesNoPaneOfAWindowOpenedMeanwhile(t *testing.T) {
	d, sp := startTestDaemon(t)
	for round := range 60 {
		sess := makeSessionWithWindow(t, d, "doomed")
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				answerWithin(t, sp, "new-window", map[string]any{"session": "doomed", "focus": false})
			})
		}
		wg.Go(func() {
			answerWithin(t, sp, "kill-session", map[string]any{"session": "doomed"})
		})
		wg.Wait()
		if d.manager.GetSession("doomed") != nil {
			t.Fatalf("round %d: kill-session left the session", round)
		}
		if n := sess.PTYCount(); n != 0 {
			for _, id := range sess.ListPTYIDs() {
				_ = sess.ClosePTY(id)
			}
			t.Fatalf("round %d: the killed session holds %d panes: a window opened during the kill started a shell nothing closes", round, n)
		}
	}
}

const killRaceWait = 20 * time.Second * testDeadlineScale

func answerWithin(t *testing.T, sp, verb string, params map[string]any) (map[string]any, bool) {
	t.Helper()
	conn, err := net.DialTimeout("unix", sp, 3*time.Second)
	if err != nil {
		t.Errorf("dial: %v", err)
		return nil, false
	}
	defer conn.Close()
	line := `{"id":1,"verb":"` + verb + `","params":` + jsonParams(params) + `}`
	_ = conn.SetDeadline(time.Now().Add(killRaceWait))
	if _, err := conn.Write([]byte(line + "\n")); err != nil {
		t.Errorf("write %s: %v", verb, err)
		return nil, false
	}
	raw, err := bufio.NewReaderSize(conn, 1<<20).ReadBytes('\n')
	if err != nil {
		return nil, false
	}
	var resp map[string]any
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Errorf("decode %s answer %q: %v", verb, raw, err)
		return nil, false
	}
	return resp, true
}
