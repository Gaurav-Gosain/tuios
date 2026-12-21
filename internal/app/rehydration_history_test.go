package app

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

func TestSwitchAfterHiddenResizeKeepsHistory(t *testing.T) {
	r := newRig(t, 1)
	w := r.win(0)
	if !r.client.HasFeature(session.FeatureRemoteHistory) {
		t.Skip("this backend does not number its history")
	}
	size := func(cols, rows int) {
		t.Helper()
		border := 2 * w.BorderOffset()
		w.Resize(cols+border, rows+border)
		var width, height int
		rigWaitUntil(t, fmt.Sprintf("daemon pane size %dx%d", cols, rows), func() bool {
			width, height = r.ptySize(w.PTYID)
			return width == cols && height == rows
		})
	}
	daemon := func() *session.TerminalState {
		t.Helper()
		state, err := r.daemonCells(w.PTYID, 1000)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	waitFor := func(line string) {
		t.Helper()
		rigWaitUntil(t, "daemon receives "+line, func() bool {
			return strings.Contains("\n"+stateText(daemon()), "\n"+line+"\n")
		})
	}
	send := func(phase string) {
		t.Helper()
		if err := r.client.WritePTY(w.PTYID, []byte(phase+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	size(18, 4)
	r.startPTY(w.PTYID, `stty -echo; printf 'READY\n'; while IFS= read -r phase; do case "$phase" in seed) i=1; while [ $i -lt 20 ]; do printf 'OLD\n'; i=$((i+1)); done; printf 'END''OLD\n';; one) printf 'NEW1\nNEW2\n';; two) printf 'NEW3\nNEW4\nNEW5\n\033[1;1H';; esac; done`)
	waitFor("READY")
	send("seed")
	waitFor("ENDOLD")
	rigWaitUntil(t, "client gets the guest output", func() bool {
		return strings.Contains(clientText(w), "\nENDOLD\n")
	})
	w.DrainPendingOutput()
	r.m.SwitchToWorkspace(2)
	if r.m.SubscribedPTYs[w.PTYID] {
		t.Fatal("pane remains subscribed after leaving its workspace")
	}
	send("one")
	waitFor("NEW2")
	size(9, 9)
	send("two")
	waitFor("NEW5")
	rigWaitUntil(t, "guest moved its cursor home", func() bool {
		return daemon().CursorY == 0
	})
	size(18, 4)
	full := daemon()
	if !strings.Contains("\n"+stateText(full), "\nNEW1\nNEW2\n") {
		t.Fatalf("daemon did not retain both markers: %q", stateText(full))
	}
	r.m.SwitchToWorkspace(1)
	if !r.m.SubscribedPTYs[w.PTYID] {
		t.Fatal("pane did not resubscribe")
	}
	w.DrainPendingOutput()
	text := "\n" + clientText(w)
	if !strings.Contains(text, "\nNEW1\nNEW2\n") {
		t.Fatalf("returning pane lost history before the restored screen: %q", text)
	}
}

func TestSwitchAfterHiddenHistoryClear(t *testing.T) {
	for _, tc := range []struct {
		name   string
		refill bool
	}{{"empty", false}, {"refilled", true}} {
		t.Run(tc.name, func(t *testing.T) {
			checkHistoryClear(t, tc.refill)
		})
	}
}

func checkHistoryClear(t *testing.T, refill bool) {
	t.Helper()
	r := newRig(t, 1)
	if !r.client.HasFeature(session.FeatureRemoteHistory) {
		t.Skip("this backend does not number its history")
	}
	w := r.win(0)
	r.feedPTY(w.PTYID, "i=1; while [ $i -le 80 ]; do printf 'OLD-%d\\n' \"$i\"; i=$((i+1)); done; echo B''EFORE", "BEFORE")
	r.settle()
	if !strings.Contains(clientText(w), "OLD-20\n") {
		t.Fatal("control did not put OLD-20 into the client's history")
	}
	r.m.SwitchToWorkspace(2)
	if r.m.SubscribedPTYs[w.PTYID] {
		t.Fatal("pane remains subscribed after leaving its workspace")
	}

	if err := clearScrollbackInDaemon(clearScrollbackRequest{Session: r.session, Window: w.ID, Build: "test"}); err != nil {
		t.Fatal(err)
	}
	rigWaitUntil(t, "daemon clears its scrollback", func() bool {
		state, err := r.daemonCells(w.PTYID, 1000)
		return err == nil && state != nil && state.ScrollbackLen == 0
	})
	if refill {
		r.feedPTY(w.PTYID, `i=1; while [ $i -le 60 ]; do printf 'POST-%d\n' "$i"; i=$((i+1)); done; echo AFT''ER`, "AFTER")
	}
	r.m.SwitchToWorkspace(1)
	r.settle()
	if refill && !strings.Contains(clientText(w), "\nPOST-20\n") {
		t.Fatal("returning pane lost history written after clear")
	}
	if strings.Contains(clientText(w), "OLD-20\n") {
		t.Fatal("scrollback clear while hidden left OLD-20 visible in the client's scrollback after switching back")
	}
}

func TestSwitchAfterHistoryGapReadsOlderRowsFromDaemon(t *testing.T) {
	r := newRig(t, 1)
	if !r.client.HasFeature(session.FeatureRemoteHistory) {
		t.Skip("this backend does not number its history")
	}
	const suffix = 8
	r.m.SnapshotScrollback = suffix
	w := r.win(0)
	r.feedPTY(w.PTYID, `i=1; while [ $i -le 50 ]; do printf 'OLD-%d\n' "$i"; i=$((i+1)); done; echo INIT''IAL`, "INITIAL")
	r.settle()
	if !strings.Contains(clientText(w), "\nOLD-10\n") {
		t.Fatal("the client has no earlier history")
	}
	r.m.SwitchToWorkspace(2)
	r.feedPTY(w.PTYID, `i=1; while [ $i -le 60 ]; do printf 'GAP-%d\n' "$i"; i=$((i+1)); done; echo FIN''ISHED`, "FINISHED")
	r.m.SwitchToWorkspace(1)
	r.settle()
	compareSides(t, r, w.PTYID)

	daemon, err := r.daemonCells(w.PTYID, 1000)
	if err != nil {
		t.Fatal(err)
	}
	marker := -1
	for i, row := range daemon.Scrollback {
		if stateRow(row) == "GAP-10" {
			marker = i
			break
		}
	}
	w.RLockIO()
	local := w.Terminal.ScrollbackLen()
	w.RUnlockIO()
	if local != suffix || marker < 0 || marker >= daemon.ScrollbackLen-local {
		t.Fatalf("expected %d local rows and a daemon-only marker, got %d local rows and marker index %d", suffix, local, marker)
	}
	rigWaitUntil(t, "copy mode fetches history across the gap", func() bool {
		w.RLockIO()
		defer w.RUnlockIO()
		line := w.ScrollbackLine(marker)
		return line != nil && strings.TrimSpace(line.String()) == "GAP-10"
	})
}

func TestLegacyIdleSwitchAfterBoundedAttach(t *testing.T) {
	if testknob.String("history_cursor") != "off" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLegacyIdleSwitchAfterBoundedAttach$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), testknob.Env+"="+testknob.Merge(os.Getenv(testknob.Env), "history_cursor=off"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("legacy client fixture: %v\n%s", err, out)
		}
		return
	}

	r := newRig(t, 1)
	if !r.client.HasFeature(session.FeatureRemoteHistory) {
		t.Skip("this backend does not number its history")
	}
	if r.client.HasFeature(session.FeatureHistoryCursor) {
		t.Fatal("the client negotiated the new cursor in the legacy fixture")
	}
	ptyID := r.win(0).PTYID
	r.feedPTY(ptyID, `i=1; while [ $i -le 1200 ]; do printf 'ATTACH-%d\n' "$i"; i=$((i+1)); done; echo REA''DY`, "READY")
	r.detach()
	r.attach()
	w := r.winByPTY(ptyID)
	r.settle()

	localDepth := func() int {
		w.RLockIO()
		defer w.RUnlockIO()
		return w.Terminal.ScrollbackLen()
	}
	if n, total := localDepth(), w.ScrollbackLenSync(); n != session.DefaultStateScrollback || total <= n {
		t.Fatalf("bounded attach holds %d rows locally and %d total", n, total)
	}
	r.m.SwitchToWorkspace(2)
	r.m.SwitchToWorkspace(1)
	r.settle()

	compareSides(t, r, ptyID)
	if n := localDepth(); n != session.DefaultStateScrollback {
		t.Fatalf("idle legacy restore grew the local ring to %d rows", n)
	}
}
