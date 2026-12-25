package session

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func waitSubscriptions(d *Daemon) int {
	d.events.mu.Lock()
	defer d.events.mu.Unlock()
	return len(d.events.subs)
}

func TestWaitAnyMailAndCleanup(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, a, b := twoWindowSession(t, d, "mail")
	c := dialVerb(t, sp)
	writer := dialVerb(t, sp)
	before := waitSubscriptions(d)
	done := make(chan map[string]any, 1)
	go func() {
		done <- c.call(t, `{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[{"condition":"session-exists","session":"later"},{"condition":"agent-message","session":"mail","window":"`+b+`"}],"timeout":5000}}`)
	}()
	waitFor(t, "both subscriptions", func() bool { return waitSubscriptions(d) == before+2 })
	result(t, writer.call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"mail","from":"`+a+`","to":"`+b+`","text":"hello"}}`))
	r := result(t, <-done)
	if r["condition"] != "agent-message" || r["index"] != float64(1) {
		t.Fatal(r)
	}
	waitFor(t, "losing subscription removed", func() bool { return waitSubscriptions(d) == before })
	if _, ok := d.agents.firstUnread(s.ID, b, 0); !ok {
		t.Fatal("the wait consumed mail")
	}
}

func TestWaitAnyFileChangedAndDeadline(t *testing.T) {
	_, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	path := filepath.Join(t.TempDir(), "build")
	if err := os.WriteFile(path, []byte("start"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	req := func(ms int) string {
		return fmt.Sprintf(`{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[{"condition":"pid","pid":%d},{"condition":"file-changed","path":%q,"after":%q}],"timeout":%d}}`, os.Getpid(), path, WaitFileStampAt(path, info), ms)
	}
	if code := errCode(t, c.call(t, req(100))); code != ErrVerbTimeout {
		t.Fatal(code)
	}
	done := make(chan map[string]any, 1)
	go func() { done <- c.call(t, req(4000)) }()
	select {
	case r := <-done:
		t.Fatalf("early response %v", r)
	case <-time.After(100 * time.Millisecond):
	}
	if err := os.WriteFile(path, []byte("done"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := result(t, <-done); r["condition"] != "file-changed" || r["path"] != path {
		t.Fatal(r)
	}
}

type idleWaitConn struct {
	net.Conn
	raw    syscall.RawConn
	checks atomic.Int32
}

func (c *idleWaitConn) SyscallConn() (syscall.RawConn, error) {
	c.checks.Add(1)
	return c.raw, nil
}

type idleWaitRaw struct{ syscall.RawConn }

func (idleWaitRaw) Read(func(uintptr) bool) error { return nil }

func TestWaitAnyIdleConnectionDoesNotPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn, peer := net.Pipe()
		defer conn.Close()
		defer peer.Close()
		c := &idleWaitConn{Conn: conn, raw: idleWaitRaw{}}
		d := &Daemon{ctx: t.Context()}
		deadline, stop := d.waitDeadline(&connState{conn: c}, time.Minute)
		defer stop()
		synctest.Wait()
		before := c.checks.Load()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if n := c.checks.Load() - before; n != 0 {
			t.Fatalf("%d socket checks during an idle wait", n)
		}
		select {
		case <-deadline.Done():
			t.Fatal("ended early")
		default:
		}
	})
}

func TestWaitAnyChecksEachCondition(t *testing.T) {
	d, _ := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	cs := &connState{}
	cs.scope.Store(&connScope{readOnly: true})
	for _, test := range []struct {
		second string
		code   string
	}{
		{fmt.Sprintf(`{"condition":"file-changed","path":%q}`, filepath.Join(t.TempDir(), "log")), ErrVerbForbidden},
		{`{"condition":"any"}`, ErrVerbInvalidParams},
		{`{"condition":"unknown"}`, ErrVerbInvalidParams},
		{`{"condition":"window-idle","timeout":1}`, ErrVerbInvalidParams},
	} {
		_, err := d.verbWaitFor(cs, []byte(`{"condition":"any","conditions":[{"condition":"session-exists","session":"work"},`+test.second+`]}`))
		if err == nil || err.Code != test.code {
			t.Fatalf("%s: %v", test.second, err)
		}
	}
}

func TestWaitAnyRevokedWhileQuiet(t *testing.T) {
	d, sp, caller, target, _ := scopeFixture(t)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, caller })
	d.manager.grants.set(caller, new(GrantRead))
	c := dialVerb(t, sp)
	before := waitSubscriptions(d)
	c.send(t, fmt.Sprintf(`{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[{"condition":"window-output","window":%q,"pattern":"FIRST_MARK"},{"condition":"window-output","window":%q,"pattern":"SECOND_MARK"}],"timeout":10000}}`, target, target))
	waitForSubscribers(t, d, before+2)
	d.manager.grants.set(caller, new(Grants))
	mustRefuse(t, c.readResp(t), ErrVerbForbidden, "quiet wait")
	waitFor(t, "subscriptions removed", func() bool {
		return waitSubscriptions(d) == before
	})
}

func TestWaitAnyValidatesBeforeMatching(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "ready")
	c := dialVerb(t, sp)
	const match = `{"condition":"session-exists","session":"ready"}`
	for _, bad := range []string{
		`{"condition":"pid","pid":-1}`,
		`{"condition":"file","path":"relative"}`,
		`{"condition":"pid","pid":1,"after":"bad"}`,
		`{"condition":"window-output","pattern":"ok","source":"bad"}`,
		`{"condition":"window-output","pattern":"["}`,
		`{"condition":"agent-state","until":"broken"}`,
		`{"condition":"command-finished","session":"ready","command_seq":3}`,
		`{"condition":"hold-released"}`,
		`{"condition":"session-exists"}`,
	} {
		for _, pair := range []string{bad + "," + match, match + "," + bad} {
			r := c.call(t, `{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[`+pair+`],"timeout":1000}}`)
			if r["result"] != nil || errCode(t, r) != ErrVerbInvalidParams {
				t.Errorf("accepted %s: %v", pair, r)
			}
		}
	}
}

func TestWaitAnyAppliedOutput(t *testing.T) {
	for _, resize := range []bool{false, true} {
		t.Run(fmt.Sprintf("resize=%t", resize), func(t *testing.T) {
			d, sp := startTestDaemon(t)
			s := makeSessionWithWindow(t, d, "work")
			p, err := d.resolvePTYForTarget(s, "")
			if err != nil {
				t.Fatal(err)
			}
			c := dialVerb(t, sp)
			before := waitSubscriptions(d)
			c.send(t, `{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[{"condition":"session-exists","session":"later"},{"condition":"window-output","session":"work","pattern":"APPLIED_MARK"}],"timeout":4000}}`)
			waitForSubscribers(t, d, before+2)
			chunk := vtChunk{data: []byte("\r\nAPPLIED_MARK\r\n")}
			p.terminalMu.Lock()
			chunk.seq = p.vtSeq + int64(len(chunk.data))
			if resize {
				_, _ = p.terminal.Write(chunk.data)
				chunk = vtChunk{width: p.terminal.Width() + 1, height: p.terminal.Height()}
			}
			p.terminalMu.Unlock()
			start := time.Now()
			p.feedVT(chunk, false)
			if got := result(t, c.readResp(t)); got["index"] != float64(1) {
				t.Fatal(got)
			}
			if time.Since(start) > 2*time.Second {
				t.Fatal("match waited for the deadline")
			}
		})
	}
}

func TestWaitAnyDoesNotJoinOtherScans(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	started, release := make(chan struct{}, 1), make(chan struct{})
	hook := func(time.Duration) {
		select {
		case started <- struct{}{}:
		case <-release:
		}
		<-release
	}
	waitOutputCaptured.Store(&hook)
	defer waitOutputCaptured.Store(nil)
	defer close(release)
	c := dialVerb(t, sp)
	c.send(t, `{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[{"condition":"window-output","session":"work","pattern":"NOT_HERE"},{"condition":"session-exists","session":"ready"}],"timeout":5000}}`)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not start")
	}
	makeSessionWithWindow(t, d, "ready")
	if got := result(t, c.readResp(t)); got["index"] != float64(1) {
		t.Fatal(got)
	}
}

func TestWaitAnyReconnectIdentity(t *testing.T) {
	_, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	check := func(condition string) {
		t.Helper()
		r := c.call(t, `{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[{"condition":"session-exists","session":"later"},`+condition+`],"timeout":500}}`)
		if r["result"] == nil {
			t.Errorf("%s: %v", condition, r)
		}
	}
	if start, ok := processStartTime(os.Getpid()); ok {
		check(fmt.Sprintf(`{"condition":"pid","pid":%d,"after":"%d"}`, os.Getpid(), start+1))
	}
	dir := t.TempDir()
	path, next := filepath.Join(dir, "file"), filepath.Join(dir, "new")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stamp := WaitFileStampAt(path, info)
	if err := os.WriteFile(next, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(next, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
	check(fmt.Sprintf(`{"condition":"file-changed","path":%q,"after":%q}`, path, stamp))
}

func TestWaitAnyDanglingLink(t *testing.T) {
	_, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	dir := t.TempDir()
	path := filepath.Join(dir, "link")
	middle := filepath.Join(t.TempDir(), "middle")
	if err := os.Symlink(middle, path); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink("other/target", middle); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(middle), "other")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	c.send(t, fmt.Sprintf(`{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[{"condition":"session-exists","session":"later"},{"condition":"file-changed","path":%q,"after":"missing"}],"timeout":1500}}`, path))
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(other, "target"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := result(t, c.readResp(t)); got["path"] != path {
		t.Fatal(got)
	}
}

func TestWaitAnyStopsFileScan(t *testing.T) {
	w := fileWaiter{re: regexp.MustCompile("DONE")}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if line, found := w.scan(ctx, []byte("DONE\n")); found || len(w.carry) > 0 {
		t.Fatalf("scanned after cancellation: %q", line)
	}
}

func TestWaitAnyLinkLoop(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "loop")
	if err := os.Symlink("loop", path); err != nil {
		t.Skip(err)
	}
	w := fileWaiter{path: path}
	defer w.close()
	if err := w.watch(); err == nil {
		t.Fatal("accepted a symlink loop")
	}
}

func TestWaitAnyNamesTheAgent(t *testing.T) {
	f := newSelectFixture(t)
	if err := f.api.RenameDaemonWindow(f.apiCodex, "api"); err != nil {
		t.Fatal(err)
	}
	if err := f.api.RenameDaemonWindow(f.apiClaude, "web"); err != nil {
		t.Fatal(err)
	}
	r := result(t, f.c.call(t, `{"id":1,"verb":"wait-for","params":{"condition":"any","conditions":[{"condition":"agent-state","select":"session:api-fan-retry name:api,web","until":"idle"},{"condition":"session-exists","session":"later"}],"timeout":1000}}`))
	if r["name"] != "api" || r["window"] != f.apiCodex || r["state"] != "idle" {
		t.Fatal(r)
	}
}
