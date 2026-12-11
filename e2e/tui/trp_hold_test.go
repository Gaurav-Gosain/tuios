package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuitest"
)

func trpCutClient(t *testing.T, base string, srv trpServer) (term *tuitest.Terminal, clientLog string, cut, resume func()) {
	t.Helper()
	knobs := t.TempDir()
	cutFile, holdFile := filepath.Join(knobs, "cut"), filepath.Join(knobs, "hold")
	clientLog = filepath.Join(knobs, "client.log")
	term = startIn(t, base, startOpts{
		args: []string{"connect", "--pin", srv.pin, srv.uri("/work"), "--log", clientLog},
		env:  []string{testknob.Env + "=trp_cut=" + cutFile + ",trp_hold=" + holdFile, "SSH_AUTH_SOCK="},
	})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "╰──")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	cut = func() {
		t.Helper()
		if err := os.WriteFile(holdFile, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cutFile, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the client never cut its connection", uiTimeout, func() (bool, string) {
			log := trpReadLog(clientLog)
			return strings.Contains(log, "lost the connection"), log
		})
	}
	resume = func() {
		t.Helper()
		if err := os.Remove(holdFile); err != nil {
			t.Fatal(err)
		}
	}
	return term, clientLog, cut, resume
}

// TestTRPSendKeysDoesNotWaitForACutOffClient cuts the link of a full client
// over TRP, then types 1000 lines into the far session with send-keys on the
// far machine. send-keys with no window goes to the attached client when
// there is one, so before the fix each call waited 10 s for a client that
// could not answer, and failed.
//
// What it must do, and how each check could pass wrongly:
//   - Each send-keys returns at once and succeeds: a call that waited for
//     the client takes 10 s and fails, so a limit of 3 s catches it.
//   - The keys reach the pane while the client is cut off: the far pane
//     shows the last line before the client resumes, read on the far
//     machine with capture-pane.
//   - The client shows the final screen after the resume, so the keys were
//     not lost and the resume did not show an old screen.
//   - After the resume, send-keys goes to the client again ("sent_to":
//     "client"), so the client is not left marked as away.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with the knob client_away=off on the far daemon, the daemon does not
//     list the feature, the server never marks the client away, and the test
//     fails at "send-keys waited for the cut-off client".
func TestTRPSendKeysDoesNotWaitForACutOffClient(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	term, clientLog, cut, resume := trpCutClient(t, base, srv)

	if out, err := tuiosCLI(t, remote, "call", "send-keys", `{"session":"work","keys":"Enter"}`); err != nil || !strings.Contains(out, `"sent_to":"client"`) {
		t.Fatalf("ASSERTION: send-keys with the client attached did not go to the client: %v: %s", err, out)
	}
	cut()

	calls := []string{
		`{"session":"work","keys":"clear; n=0\r","raw":true}`,
		`{"session":"work","keys":"echo HL$((n+=1))\r","raw":true,"repeat":1000}`,
		`{"session":"work","keys":"clear; echo HL$n HOLD-$((6*7))-END\r","raw":true}`,
	}
	for _, params := range calls {
		start := time.Now()
		out, err := tuiosCLI(t, remote, "call", "send-keys", params)
		took := time.Since(start)
		t.Logf("send-keys %s: %s in %v", params, strings.TrimSpace(out), took)
		if err != nil || took > 3*time.Second {
			t.Fatalf("ASSERTION: send-keys waited for the cut-off client: %v after %v: %s\n%s", err, took, out, trpReadLog(srv.log))
		}
		if !strings.Contains(out, `"sent_to":"window"`) {
			t.Fatalf("ASSERTION: send-keys did not type into the pane while the client was cut off: %s", out)
		}
	}
	const final = "HL1000 HOLD-42-END"
	waitUntil(t, "the far pane never ran the 1000 lines", uiTimeout, func() (bool, string) {
		out, _ := tuiosCLI(t, remote, "capture-pane", "-s", "work")
		return strings.Contains(out, final), out
	})
	if strings.Contains(term.Screen().Text(), final) {
		t.Fatalf("ASSERTION: the client showed the final screen while the link was cut, so the cut was not real\n%s", term.Snapshot())
	}

	resume()
	if err := term.WaitForText(final, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the client never showed the final screen after the resume: %v\n%s\n%s", err, term.Snapshot(), trpReadLog(clientLog))
	}
	if log := trpReadLog(clientLog); !strings.Contains(log, "resumed the session") {
		t.Fatalf("ASSERTION: the client did not resume its session:\n%s", log)
	}
	waitUntil(t, "send-keys never went to the client again after the resume", uiTimeout, func() (bool, string) {
		out, err := tuiosCLI(t, remote, "call", "send-keys", `{"session":"work","keys":"Enter"}`)
		return err == nil && strings.Contains(out, `"sent_to":"client"`), out
	})
	trpStateArtifact(t, "trp-hold-send-keys", map[string]string{"final": final}, term.Snapshot())
	alive(t, term, "after send-keys during a cut over TRP")
}

// TestTRPServerEndsASessionAfterTheHold runs the server with --hold 2s. A
// client that comes back after the hold gets a new session: the server must
// not resume a session it no longer holds, although the resume token of the
// client is still valid.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with Held left out of the server's session.ServerConfig, the handshake
//     resumes a session the server ended, the server then refuses it, the
//     client tries again forever, and the test fails at "the client never
//     connected again".
func TestTRPServerEndsASessionAfterTheHold(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	if out, err := trpCLI(t, remote, nil, "server", "--listen", "127.0.0.1:0", "--hold", "-1s"); err == nil || !strings.Contains(out, "--hold must be 0 or more") {
		t.Fatalf("ASSERTION: a negative --hold was not refused: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote, "--hold", "2s")
	_, clientLog, cut, resume := trpCutClient(t, base, srv)
	cut()
	waitUntil(t, "the server never ended the held session", uiTimeout, func() (bool, string) {
		log := trpReadLog(srv.log)
		return strings.Contains(log, "ended a session of key"), log
	})
	resume()
	waitUntil(t, "the client never connected again", uiTimeout, func() (bool, string) {
		log := trpReadLog(clientLog)
		return strings.Count(log, "trp: connected to") >= 2, log
	})
	log := trpReadLog(clientLog)
	if strings.Count(log, "resumed the session") > 0 {
		t.Fatalf("ASSERTION: the client resumed a session that the server ended:\n%s\n%s", log, trpReadLog(srv.log))
	}
}

type heldCost struct {
	RSSKiB   int
	CPUTicks int
	Switches int
	Threads  int
}

func readHeldCost(t *testing.T, pid int) heldCost {
	t.Helper()
	var c heldCost
	dir := "/proc/" + strconv.Itoa(pid)
	status, err := os.ReadFile(dir + "/status")
	if err != nil {
		t.Fatalf("read the status of pid %d: %v", pid, err)
	}
	for line := range strings.Lines(string(status)) {
		if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			c.RSSKiB, _ = strconv.Atoi(strings.Fields(v)[0])
		}
	}
	stat, err := os.ReadFile(dir + "/stat")
	if err != nil {
		t.Fatalf("read the stat of pid %d: %v", pid, err)
	}
	f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+2:]))
	ut, _ := strconv.Atoi(f[11])
	st, _ := strconv.Atoi(f[12])
	c.CPUTicks = ut + st
	tasks, _ := filepath.Glob(dir + "/task/*/status")
	for _, task := range tasks {
		b, err := os.ReadFile(task)
		if err != nil {
			continue
		}
		c.Threads++
		for line := range strings.Lines(string(b)) {
			if strings.Contains(line, "ctxt_switches:") {
				n, _ := strconv.Atoi(strings.Fields(line)[1])
				c.Switches += n
			}
		}
	}
	return c
}

// TestTRPHoldCost measures what one held session costs the TRP server: it
// cuts a full client and reads the memory, the CPU time and the context
// switches of the server over TUIOS_TRP_HOLD_COST seconds. It is a
// measurement, not a check, and runs only when that variable is set.
//
//	TUIOS_TRP_HOLD_COST=600 just e2e '^TestTRPHoldCost$' -v
func TestTRPHoldCost(t *testing.T) {
	secs, _ := strconv.Atoi(os.Getenv("TUIOS_TRP_HOLD_COST"))
	if secs <= 0 {
		t.Skip("set TUIOS_TRP_HOLD_COST to the seconds to measure")
	}
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	idle := readHeldCost(t, srv.pid)
	term, _, cut, resume := trpCutClient(t, base, srv)
	attached := readHeldCost(t, srv.pid)
	cut()
	pause(t, "let the server notice the cut and settle", 30*time.Second)
	start := readHeldCost(t, srv.pid)
	pause(t, "measure the held session", time.Duration(secs)*time.Second)
	end := readHeldCost(t, srv.pid)
	ended := strings.Count(trpReadLog(srv.log), "ended a session")
	report := fmt.Sprintf("server pid %d, %d s held\nno session: %+v\nattached:   %+v\nheld start: %+v\nheld end:   %+v\nover the hold: %d KiB RSS, %d CPU ticks, %d context switches; sessions ended: %d\n",
		srv.pid, secs, idle, attached, start, end, end.RSSKiB-start.RSSKiB, end.CPUTicks-start.CPUTicks, end.Switches-start.Switches, ended)
	t.Log(report)
	trpStateArtifact(t, "trp-hold-cost", map[string]heldCost{"idle": idle, "attached": attached, "start": start, "end": end}, report)
	resume()
	_ = term
}
