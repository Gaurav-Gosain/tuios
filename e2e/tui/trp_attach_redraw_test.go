package tuie2e

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestTRPPartialRedrawAfterAttach(t *testing.T) {
	for _, count := range []int{100, 1000} {
		t.Run(fmt.Sprint(count), func(t *testing.T) { checkAttachRedraw(t, count, true) })
	}
}

func TestTRPReplayAcrossAttach(t *testing.T) {
	for _, count := range []int{700, 1000} {
		t.Run(fmt.Sprint(count*80), func(t *testing.T) { checkAttachRedraw(t, count, false) })
	}
}

func checkAttachRedraw(t *testing.T, count int, settled bool) {
	t.Helper()
	requireReal(t, "uses an isolated TRP server")
	t.Setenv("SSH_AUTH_SOCK", "")
	far := remoteMachine(t)
	writeConfig(t, far, interactTiled+"layout = \"master-stack\"\n")
	startProfiledDaemon(t, far)
	mustCLI(t, far, "new", interactSession, "--detach")
	local := func() *tuitest.Terminal {
		return startIn(t, far, startOpts{cols: perfCols, rows: perfRows, args: []string{"attach", interactSession}, env: perfEnvVars(), noChecks: true})
	}
	first := local()
	waitWindowCount(t, first, 1, "seed pane")
	id := firstWindowID(t, far, interactSession)
	send := func(s string) {
		t.Helper()
		if err := paneSend(far, interactSession, id, s+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	send("seq 1 10100 | sed 's/^/line-/'; printf 'ZZ%02dOK\\n' 0")
	if err := first.WaitForText("ZZ00OK", shellTimeout); err != nil {
		t.Fatal(err)
	}
	time.Sleep(interactQuiet)
	_ = first.Close()
	attached := func() bool {
		var list []struct{ Session string }
		if err := json.Unmarshal([]byte(mustCLI(t, far, "list-clients", "--json")), &list); err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.Session == interactSession {
				return true
			}
		}
		return false
	}
	waitUntil(t, "seed client still attached", uiTimeout, func() (bool, string) { return !attached(), "" })
	near := t.TempDir()
	killDaemon(t, near)
	trpAuthorize(t, far, trpKey(t, near))
	srv := startTRPServer(t, far)
	link := startUDPLink(t, srv.port, 100*time.Millisecond, 0)
	srv.port = link.port()
	w := &da1Watcher{seen: make(chan struct{}, 1)}
	remote := startIn(t, near, startOpts{cols: perfCols, rows: perfRows, args: []string{"connect", "--pin", srv.pin, srv.uri("/" + interactSession)}, env: perfEnvVars(), out: w, noChecks: true})
	go func() {
		select {
		case <-w.seen:
			_ = remote.Type(da1Reply)
		case <-time.After(bootTimeout):
		}
	}()
	deadline := time.Now().Add(bootTimeout)
	for !attached() {
		if time.Now().After(deadline) {
			t.Fatal("remote client did not attach")
		}
		time.Sleep(5 * time.Millisecond)
	}
	prefix := "printf '\\033[2J\\033[1;1HANCHOR%04d\\033[4;1H' 4321;"
	if settled {
		if err := remote.WaitForText("ZZ00OK", bootTimeout); err != nil {
			t.Fatal(err)
		}
		time.Sleep(750 * time.Millisecond)
		if !strings.Contains(remote.Snapshot(), "line-10081 ") {
			t.Fatal("initial snapshot lacks row 10081")
		}
		prefix = "printf '\\033[4;1H';"
	}
	send(prefix + fmt.Sprintf("awk 'BEGIN {for(i=0;i<%d;i++)printf \"%%079d\\r\",i}';printf '\\033[6;1HFIN%%04dOK\\n' 9876", count))
	const end = "FIN9876OK"
	if err := remote.WaitForText(end, bootTimeout); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	sync := strings.Contains(trpReadLog(srv.log), "caught up")
	if settled && count == 1000 && !sync {
		t.Error("the redraw did not exercise state sync")
	}
	daemon, _ := captureRun(t, far, interactSession, id)
	cursor := func(term *tuitest.Terminal) string { return fmt.Sprint(term.Screen().Cursor()) }
	screen, pos := remote.Snapshot(), cursor(remote)
	fresh := local()
	if err := fresh.WaitForText(end, bootTimeout); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	rows := strings.Split(strings.TrimSuffix(daemon, "\n"), "\n")
	if len(rows) < 7 || !strings.Contains(rows[5], end) {
		t.Fatalf("daemon missing row six: %q", daemon)
	}
	if !settled && !strings.HasPrefix(rows[0], "ANCHOR4321") {
		t.Fatal("daemon missing top marker")
	}
	var guest struct {
		X       int  `json:"cursor_x"`
		Y       int  `json:"cursor_y"`
		Visible bool `json:"cursor_visible"`
	}
	if err := json.Unmarshal([]byte(mustCLI(t, far, "get-window", "-s", interactSession, id, "--json")), &guest); err != nil {
		t.Fatal(err)
	}
	check := func(name, frame, position string) {
		t.Helper()
		text := strings.Split(frame, "\n")
		matched := 0
		var missing []int
		for i, row := range rows {
			row = strings.TrimRight(row, " ")
			if row == "" {
				continue
			}
			if i+1 >= len(text) || !strings.HasPrefix(text[i+1], "│"+row) {
				missing = append(missing, i+1)
				continue
			}
			if strings.HasPrefix(row, "line-") {
				matched++
			}
		}
		t.Logf("%s rows=%d top=%t end=%t cursor=%s guest=%+v sync=%t", name, matched, strings.Contains(frame, "ANCHOR4321"), strings.Contains(frame, end), position, guest, sync)
		if len(missing) > 0 || (settled && matched != 45) {
			t.Errorf("%s disagrees with daemon on rows %v", name, missing)
		}
		if position != cursor(fresh) || position != fmt.Sprint(guest.X+1, guest.Y+1, guest.Visible) {
			t.Errorf("%s cursor differs", name)
		}
	}
	check("remote", screen, pos)
	check("local", fresh.Snapshot(), cursor(fresh))
	_ = fresh.Close()
	if err := remote.SendKeys("echo ROUTE-$((41+2))\r"); err != nil {
		t.Fatal(err)
	}
	if err := remote.WaitForText("ROUTE-43", bootTimeout); err != nil {
		t.Fatal(err)
	}
	after, _ := captureRun(t, far, interactSession, id)
	if strings.Count(after, "ROUTE-43") != 1 || strings.Count(remote.Snapshot(), "ROUTE-43") != 1 {
		t.Error("expected one reply in the original pane")
	}
	t.Log("one reply in the original pane")
}
