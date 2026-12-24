package session

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func shellAt(pid int) fakeProc {
	return fakeProc{foregroundInfo{comm: "zsh", argv: []string{"zsh"}, pid: pid, shellPID: pid}, true}
}

func agentIn(shellPID int) fakeProc {
	return fakeProc{foregroundInfo{comm: "claude", argv: []string{"claude"}, pid: shellPID + 1, shellPID: shellPID}, true}
}

// TestDetectionReadsWithNoSessionLock is the regression test for the poll
// holding the session's write lock across its foreground reads. Those reads are
// three sysctls a pane on darwin, so every writer in the session waited behind
// them on every tick. The resolver here checks, while it runs, that a writer
// could take the lock.
func TestDetectionReadsWithNoSessionLock(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	ptyID := ptyIDOfWindow(t, sess, id)
	matcher := newAgentMatcher(nil)

	var reads, blocked atomic.Int32
	resolve := func(p string) (foregroundInfo, bool) {
		reads.Add(1)
		if sess.stateMu.TryLock() {
			sess.stateMu.Unlock()
		} else {
			blocked.Add(1)
		}
		return fakeResolver(map[string]fakeProc{ptyID: agentIn(100)})(p)
	}
	if n := sess.applyAgentDetection(resolve, matcher.identifyDetail); n != 1 {
		t.Fatalf("promotion changed %d windows, want 1", n)
	}
	if reads.Load() == 0 {
		t.Fatal("the resolver was never called")
	}
	if b := blocked.Load(); b != 0 {
		t.Fatalf("%d of %d foreground reads ran with the session lock held", b, reads.Load())
	}
}

// TestIdleDetectionTakesNoWriteLock checks that a tick which changes nothing
// never asks for the write lock. A reader holds the lock for the whole scan:
// any attempt to take the write lock would wait for it, and the scan would not
// finish.
func TestIdleDetectionTakesNoWriteLock(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	ptyID := ptyIDOfWindow(t, sess, id)
	matcher := newAgentMatcher(nil)
	resolve := fakeResolver(map[string]fakeProc{ptyID: shellAt(100)})

	sess.applyAgentDetection(resolve, matcher.identifyDetail)
	version := sess.GetState().Version

	sess.stateMu.RLock()
	done := make(chan struct{})
	go func() {
		sess.applyAgentDetection(resolve, matcher.identifyDetail)
		close(done)
	}()
	select {
	case <-done:
		sess.stateMu.RUnlock()
	case <-time.After(2 * time.Second):
		sess.stateMu.RUnlock()
		<-done
		t.Fatal("an idle detection tick waited for the write lock")
	}
	if got := sess.GetState().Version; got != version {
		t.Fatalf("an idle tick moved the version from %d to %d", version, got)
	}
}

// TestDetectionSkipsAWindowRepointedDuringTheRead checks the re-check the
// apply step makes. The reads run with no lock, so the window can change under
// them; a reading taken for a PTY the window no longer has must not be applied
// to it.
func TestDetectionSkipsAWindowRepointedDuringTheRead(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	ptyID := ptyIDOfWindow(t, sess, id)
	matcher := newAgentMatcher(nil)

	resolve := func(p string) (foregroundInfo, bool) {
		_ = sess.mutateState(func(st *SessionState) error {
			for i := range st.Windows {
				if st.Windows[i].ID == id {
					st.Windows[i].PTYID = "elsewhere"
				}
			}
			return nil
		})
		return fakeResolver(map[string]fakeProc{ptyID: agentIn(100)})(p)
	}
	if n := sess.applyAgentDetection(resolve, matcher.identifyDetail); n != 0 {
		t.Fatalf("a reading of the old PTY changed %d windows, want 0", n)
	}
	if got := agentStateOf(t, sess, id); got != AgentStateNone {
		t.Fatalf("a reading of the old PTY set %q on the window, want none", got)
	}
}

type detectTicker struct {
	sess   *Session
	ptys   map[string]*PTY
	reads  map[string]int
	table  map[string]fakeProc
	now    int64
	quiet  int32
	ident  func(foregroundInfo) (detection, bool)
	period time.Duration
}

func newDetectTicker(sess *Session) *detectTicker {
	return &detectTicker{
		sess:   sess,
		ptys:   map[string]*PTY{},
		reads:  map[string]int{},
		table:  map[string]fakeProc{},
		now:    time.Now().UnixNano(),
		quiet:  detectQuietTicks(defaultAgentDetectInterval),
		ident:  newAgentMatcher(nil).identifyDetail,
		period: defaultAgentDetectInterval,
	}
}

func (d *detectTicker) pty(ptyID string) *PTY {
	p := d.ptys[ptyID]
	if p == nil {
		p = &PTY{}
		d.ptys[ptyID] = p
	}
	return p
}

func (d *detectTicker) output(ptyID string) {
	d.pty(ptyID).lastOutput.Store(d.now + 1)
}

func (d *detectTicker) tick() {
	d.now += int64(d.period)
	now := d.now
	resolve := func(p string) (foregroundInfo, bool) {
		d.reads[p]++
		return fakeResolver(d.table)(p)
	}
	due := func(p string) bool { return d.pty(p).detectScanDue(now, d.quiet) }
	d.sess.scanAgentDetection(resolve, d.ident, due)
}

// TestDetectionFindsAnAgentStartedSilently pins the bound the backoff keeps.
// An agent started in a quiet pane with no output at all, which is the one
// case output cannot flag, is still found within agentDetectQuietBound: five
// ticks at the default two-second interval, so ten seconds. With output, which
// is the ordinary case since typing the command echoes it, it is found on the
// next tick as before.
func TestDetectionFindsAnAgentStartedSilently(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	ptyID := ptyIDOfWindow(t, sess, id)
	d := newDetectTicker(sess)
	d.table[ptyID] = shellAt(100)

	for range 2 * d.quiet {
		d.tick()
	}
	for d.pty(ptyID).detectSkips.Load() != 0 {
		d.tick()
	}
	d.table[ptyID] = agentIn(100)
	ticks := 0
	for agentStateOf(t, sess, id) != AgentStateWorking {
		ticks++
		if ticks > int(d.quiet) {
			t.Fatalf("a silently started agent was not found in %d ticks", ticks-1)
		}
		d.tick()
	}
	if bound := time.Duration(ticks) * d.period; bound > agentDetectQuietBound {
		t.Fatalf("a silently started agent took %v to find, bound is %v", bound, agentDetectQuietBound)
	}

	sess2, id2 := bareSessionWithWindow(t)
	ptyID2 := ptyIDOfWindow(t, sess2, id2)
	d2 := newDetectTicker(sess2)
	d2.table[ptyID2] = shellAt(100)
	for range 2 * d2.quiet {
		d2.tick()
	}
	for d2.pty(ptyID2).detectSkips.Load() != 0 {
		d2.tick()
	}
	d2.table[ptyID2] = agentIn(100)
	d2.output(ptyID2)
	d2.tick()
	if got := agentStateOf(t, sess2, id2); got != AgentStateWorking {
		t.Fatalf("an agent started with output was not found on the next tick: %q", got)
	}
}

// TestIdleAgentsSkipRedundantDetectionScans ensures idle agents respect the
// quiet-pane due check instead of reading /proc for every agent on every tick.
// Waking detection because one pane printed output must scan only that pane.
func TestIdleAgentsSkipRedundantDetectionScans(t *testing.T) {
	const n = 50
	sess := &Session{
		state: &SessionState{
			Name:    "bench",
			Windows: make([]WindowState, n),
		},
		ptys:        make(map[string]*PTY, n),
		agentClaims: make(map[string]agentClaim, n),
	}
	d := newDetectTicker(sess)
	for i := range n {
		wid := "w-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		pid := "p-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		sess.state.Windows[i] = WindowState{
			ID:           wid,
			PTYID:        pid,
			AgentState:   AgentStateIdle,
			AgentHarness: "claude-code",
		}
		sess.agentClaims[wid] = agentClaim{source: AgentSourceReport, harness: "claude-code"}
		d.table[pid] = agentIn(2000 + i*2)
	}

	totalReads := func() int {
		sum := 0
		for _, c := range d.reads {
			sum += c
		}
		return sum
	}

	d.tick()
	if got := totalReads(); got != n {
		t.Fatalf("initial tick scanned %d panes, want %d", got, n)
	}

	before := totalReads()
	d.tick()
	if got := totalReads() - before; got != 0 {
		t.Fatalf("quiet tick scanned %d idle agents, want 0", got)
	}

	before = totalReads()
	d.output(sess.state.Windows[0].PTYID)
	d.tick()
	if got := totalReads() - before; got != 1 {
		t.Fatalf("single-pane output scanned %d agents, want 1", got)
	}
}

// TestQuietTranscriptSearchBacksOffAndStops checks that a pane with no new
// output stops re-searching transcript directories once backoff caps, and
// resumes as soon as the pane produces output again.
func TestQuietTranscriptSearchBacksOffAndStops(t *testing.T) {
	s := &Session{}
	now := time.Unix(1_700_000_000, 0)
	searches := 0
	for range 60 {
		if s.joinSearchDueAt("w1", 100, now) {
			searches++
		}
		now = now.Add(10 * time.Second)
	}
	if searches == 0 || searches > 5 {
		t.Fatalf("quiet pane searched %d times in 10 minutes, want 1..5", searches)
	}
	afterQuiet := searches
	for range 60 {
		if s.joinSearchDueAt("w1", 100, now) {
			searches++
		}
		now = now.Add(10 * time.Second)
	}
	if searches != afterQuiet {
		t.Fatalf("quiet pane kept searching after backoff cap: %d extra searches", searches-afterQuiet)
	}
	if !s.joinSearchDueAt("w1", 200, now) {
		t.Fatal("new output did not re-enable transcript search")
	}
}

func TestDetectorClearsQuietAgentOnReturnToShell(t *testing.T) {
	s, id := bareSessionWithWindow(t)
	p := ptyIDOfWindow(t, s, id)
	d := newDetectTicker(s)
	d.table[p] = agentIn(100)
	d.tick()
	if agentStateOf(t, s, id) != AgentStateWorking {
		t.Fatal("the detector did not find the agent")
	}
	d.table[p] = shellAt(100)
	d.tick()
	if got := agentStateOf(t, s, id); got != AgentStateNone {
		t.Fatalf("the shell is back, but the agent still shows %q", got)
	}
}

func TestActivityInterruptsDetectionBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		const interval = defaultAgentDetectInterval
		d := &Daemon{ctx: ctx, manager: &Manager{}, agentDetectInterval: interval}
		d.wakes.init()
		go d.agentMonitor()
		time.Sleep(interval + time.Millisecond)
		synctest.Wait()
		before := d.wakes.detectTicks.Load()
		d.wakes.activity()
		time.Sleep(interval + time.Millisecond)
		synctest.Wait()
		if d.wakes.detectTicks.Load() == before {
			t.Fatal("the monitor missed the first interval after activity")
		}
	})
}

func TestOutputRestartsTranscriptSearchWithinRetryInterval(t *testing.T) {
	s := &Session{}
	now := time.Unix(1_700_000_000, 0)
	for _, elapsed := range []time.Duration{0, 10, 30, 70} {
		s.joinSearchDueAt("w1", 100, now.Add(elapsed*time.Second))
	}
	if !s.joinSearchDueAt("w1", 200, now.Add(80*time.Second)) {
		t.Fatal("new output left the transcript search on a one-minute delay")
	}
}
