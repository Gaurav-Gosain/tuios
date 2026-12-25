package session

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func holdWrites(t *testing.T, f *fileSaver) (started <-chan struct{}, release func(), wrote func() []string) {
	t.Helper()
	f.wait()
	begin, open := make(chan struct{}, 16), make(chan struct{})
	var texts []string
	f.mu.Lock()
	f.write = func(_ string, data []byte) error {
		begin <- struct{}{}
		<-open
		texts = append(texts, string(data))
		return nil
	}
	f.mu.Unlock()
	released := false
	release = func() {
		if !released {
			released = true
			close(open)
		}
	}
	t.Cleanup(release)
	return begin, release, func() []string { f.wait(); return texts }
}

// TestASlowDiskDoesNotHoldTheAccessList: while the access file is being
// written to a disk that does not answer, panes ask, the person answers and
// the list is read.
func TestASlowDiskDoesNotHoldTheAccessList(t *testing.T) {
	f := newAccessFixture(t)
	first, second := f.pane("web", GrantRead), f.pane("api", GrantRead)
	started, _, _ := holdWrites(t, &f.d.access.file)
	id := f.open(first, "write")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the request was not saved")
	}
	if a, verr := f.d.answerAccess(id, "Always for this pane", "", "a test", nil); verr != nil || a == nil || !a.applied {
		t.Fatalf("the answer was not taken: %+v, %v", a, verr)
	}
	if !f.holds(first, GrantWrite) {
		t.Error("the pane does not hold what the person gave")
	}
	f.open(second, "write")
	if f.entry(second, "write") == nil {
		t.Error("the list does not show the second request")
	}
}

// TestASlowDiskDoesNotHoldTheSession: a change of an agent's state asks the
// dispatch settings while the session is locked, so a slow write of the
// settings must not hold them.
func TestASlowDiskDoesNotHoldTheSession(t *testing.T) {
	d, _ := startTestDaemon(t)
	started, _, _ := holdWrites(t, &d.dispatch.file)
	go d.dispatch.stopAll("a test")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the settings were not saved")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.dispatch.anyMode(DispatchPull, DispatchAuto)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the settings cannot be read while the disk is slow")
	}
}

// TestTheLastSaveWins: saves that arrive during a write become one write of
// the newest text, and a wait ends after it.
func TestTheLastSaveWins(t *testing.T) {
	var f fileSaver
	started, release, wrote := holdWrites(t, &f)
	f.save("x", []byte("1"))
	<-started
	f.save("x", []byte("2"))
	f.save("x", []byte("3"))
	release()
	if got := wrote(); !slices.Equal(got, []string{"1", "3"}) {
		t.Errorf("wrote %q, want the first text and the last", got)
	}
}

func (f *accessFixture) saveWithoutFsync() {
	f.t.Helper()
	f.d.access.file.stopSyncing()
	f.sess.noSync.Store(true)
	f.d.access.file.wait()
	if !f.sess.syncDoneBy(time.Now().Add(time.Minute)) {
		f.t.Fatal("a save of the session did not end")
	}
}

func (f *accessFixture) always(window, access string) string {
	f.t.Helper()
	id := f.open(window, access)
	if a, verr := f.d.answerAccess(id, "Always for this pane", "", "a test", nil); verr != nil || a == nil || !a.applied {
		f.t.Fatalf("the answer was not taken: %+v, %v", a, verr)
	}
	return f.entry(window, access).ID
}

// TestARevokeWaitsForTheDisk: the reply to a revoke comes after the list is on
// disk. On a disk that does not answer it comes after a short wait and says
// that the change is not saved. The access ends at once in both cases, and a
// grant does not wait. The saves do no fsync, so a busy disk under the test
// does not use up the wait.
func TestARevokeWaitsForTheDisk(t *testing.T) {
	f := newAccessFixture(t)
	f.saveWithoutFsync()
	first, second := f.pane("web", GrantRead), f.pane("api", GrantRead)
	f.always(first, "write")
	started, release, _ := holdWrites(t, &f.d.access.file)

	began := time.Now()
	given := f.always(second, "write")
	if took := time.Since(began); took >= saveReplyWait {
		t.Errorf("a grant waited %v for the disk", took)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the grant was not saved")
	}

	began = time.Now()
	res := result(t, f.person("remove-access", map[string]any{"id": given}))
	if took := time.Since(began); took < saveReplyWait {
		t.Errorf("the revoke answered after %v, before the wait for the disk ended", took)
	}
	if !warns(res, takenAwayUnsafe, "the access list") {
		t.Errorf("the reply does not say that the change is not on disk: %v", res["warning"])
	}
	if f.holds(second, GrantWrite) {
		t.Error("the pane holds the access after the revoke")
	}

	replied := make(chan map[string]any, 1)
	id := f.entry(first, "write").ID
	go func() { replied <- f.person("remove-access", map[string]any{"id": id}) }()
	f.until("the access has ended", func() bool { return !f.holds(first, GrantWrite) })
	select {
	case <-replied:
		t.Fatal("the revoke answered before the list was on disk")
	default:
	}
	release()
	if res := result(t, <-replied); res["warning"] != nil {
		t.Errorf("the list is on disk, and the reply warns: %v", res["warning"])
	}
}

// TestATakenSettingIsOnDiskWhenTheReplyComes: pane grants and lead answers are
// saved with the session. When either is made smaller, the reply comes after
// that file is written, or says that it is not. The saves do no fsync, so a
// busy disk under the test does not use up the wait.
func TestATakenSettingIsOnDiskWhenTheReplyComes(t *testing.T) {
	f := newAccessFixture(t)
	f.saveWithoutFsync()
	pane := f.pane("web", GrantRead)
	saved := func() WindowState {
		t.Helper()
		st, err := LoadResurrectionState("crew")
		if err != nil {
			t.Fatal(err)
		}
		w, ok := findWindowState(st, pane)
		if !ok {
			t.Fatal("the saved session does not hold the pane")
		}
		return w
	}
	lead := func(allow string) map[string]any {
		return result(t, f.person("set-lead-answers", map[string]any{"session": "crew", "window": pane, "allow": []string{allow}}))
	}
	grants := func(names ...string) map[string]any {
		return result(t, f.person("set-pane-grants", map[string]any{"session": "crew", "window": pane, "grants": names}))
	}
	lead("tools")
	grants("read", "write")
	if !f.sess.persistNow() {
		t.Fatal("the session was not saved")
	}
	if w := saved(); len(w.LeadAnswers) != 1 || w.Grants == nil || len(w.Grants) != 2 {
		t.Fatalf("saved lead answers %v and grants %v, so this proves nothing", w.LeadAnswers, w.Grants)
	}
	if res := lead("none"); res["warning"] != nil || len(saved().LeadAnswers) != 0 {
		t.Errorf("warning %v, and the saved lead answers are %v", res["warning"], saved().LeadAnswers)
	}
	if res := grants("read"); res["warning"] != nil || !slices.Equal(saved().Grants, []string{"read"}) {
		t.Errorf("warning %v, and the saved grants are %v", res["warning"], saved().Grants)
	}

	lead("tools")
	f.sess.persistMu.Lock()
	res := lead("none")
	f.sess.persistMu.Unlock()
	if !warns(res, takenAwayUnsafe, "session crew") {
		t.Errorf("the reply does not say that the change is not on disk: %v", res["warning"])
	}
}

// TestAnOlderStateNeverReplacesANewerOne: the periodic save took its copy
// before a revoke was saved, and writes after it.
func TestAnOlderStateNeverReplacesANewerOne(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	f.sess.saveLeadAnswers(pane, leadTools)
	old := f.sess.ResurrectionState()
	f.sess.saveLeadAnswers(pane, 0)
	if !f.sess.persistNow() {
		t.Fatal("the session was not saved")
	}
	if err := f.sess.persist(old); err != nil {
		t.Fatal(err)
	}
	st, err := LoadResurrectionState("crew")
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := findWindowState(st, pane); len(w.LeadAnswers) != 0 {
		t.Errorf("the older state brought back %v", w.LeadAnswers)
	}
}

// TestASlowDiskDoesNotHoldConversationsOrMail: the list of ended conversations
// and the mail that waits for another machine are read while their files are
// being written.
func TestASlowDiskDoesNotHoldConversationsOrMail(t *testing.T) {
	d, _ := startTestDaemon(t)
	talks, _, _ := holdWrites(t, &d.conversations.file)
	mail, _, _ := holdWrites(t, &d.outbox.file)
	go d.conversations.add(Conversation{Harness: "claude-code", ID: "s1"})
	go func() { _, _, _ = d.outbox.enqueue(outboxEntry{Host: "build", Session: "far", Params: []byte("{}")}) }()
	done := make(chan bool, 1)
	go func() {
		<-talks
		<-mail
		_, found := d.conversations.find("claude-code", "s1")
		done <- found && d.outbox.count("build") == 1
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Error("the new conversation or the new message is not in its list")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the lists cannot be read while the disk is slow")
	}
}

// TestAFailedSaveIsNotSaved: a write that fails does not count as saved, and
// the next one that works does.
func TestAFailedSaveIsNotSaved(t *testing.T) {
	fail := true
	f := fileSaver{write: func(string, []byte) error {
		if fail {
			return errors.New("the disk is full")
		}
		return nil
	}}
	soon := func() time.Time { return time.Now().Add(5 * time.Second) }
	f.save("x", []byte("1"))
	if f.savedBy(soon()) {
		t.Error("a write that failed counts as saved")
	}
	f.wait()
	fail = false
	f.save("x", []byte("2"))
	if !f.savedBy(soon()) {
		t.Error("a write that worked does not count as saved")
	}
}

func TestFailedRevokeDoesNotRestoreOldGrant(t *testing.T) {
	f := newAccessFixture(t)
	window := f.pane("web", GrantRead)
	id := f.always(window, "write")
	s := &f.d.access
	s.file.wait()
	s.file.mu.Lock()
	s.file.write = func(string, []byte) error { return errors.New("read-only file") }
	s.file.mu.Unlock()
	res := result(t, f.person("remove-access", map[string]any{"id": id}))
	if !warns(res, takenAwayLocked, "the access list") {
		t.Fatalf("missing warning: %v", res)
	}
	f.d.readAccess(false)
	if f.holds(window, GrantWrite) {
		t.Fatal("the older access list restored a revoked grant")
	}
	s.allowed.wait()
	if err := os.Remove(s.path + ".allowed"); err != nil {
		t.Fatal(err)
	}
	f.d.readAccess(false)
	if f.holds(window, GrantWrite) {
		t.Fatal("a missing file restored an unverified grant")
	}
}

func TestReductionRetryWarnsUntilSaved(t *testing.T) {
	f := newAccessFixture(t)
	window := f.pane("web", GrantRead)
	set := func(value string) map[string]any {
		return result(t, f.person("set-lead-answers", map[string]any{"session": "crew", "window": window, "allow": []string{value}}))
	}
	set("tools")
	if !f.sess.persistNow() {
		t.Fatal("cannot save initial permissions")
	}
	f.sess.signalHold.Store(time.Now().Add(time.Minute).UnixNano())
	defer f.sess.signalHold.Store(0)
	for range 2 {
		if res := set("none"); !warns(res, takenAwayLocked, "session crew") {
			t.Fatalf("missing warning: %v", res)
		}
	}
	f.sess.signalHold.Store(0)
	if res := set("none"); res["warning"] != nil {
		t.Fatalf("retry could not save: %v", res)
	}
}

func TestUpgradeRefusesFailedAndBlockedSaves(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	f := &d.dispatch.file
	f.write = func(string, []byte) error { return errors.New("disk full") }
	f.save("dispatch", nil)
	f.wait()
	if d.prepareSavedState() {
		t.Fatal("upgrade ignored the failed write")
	}
	entered, release, _ := holdWrites(t, f)
	f.save("dispatch", nil)
	<-entered
	began := time.Now()
	if d.prepareSavedState() || time.Since(began) > saveReplyWait+time.Second {
		t.Fatal("upgrade did not refuse a blocked write on time")
	}
	release()
	if !d.prepareSavedState() {
		t.Fatal("upgrade refused a completed save")
	}
}

func TestUpgradeWaitsForConversationProducer(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	synctest.Test(t, func(t *testing.T) {
		d := NewDaemon(&DaemonConfig{})
		release := make(chan struct{})
		d.conversations.tail = release
		d.conversations.addLater(Conversation{Harness: "example", ID: "abc", EndedAt: 2})
		done := make(chan bool, 1)
		go func() { done <- d.waitSaves() }()
		synctest.Wait()
		select {
		case <-done:
			close(release)
			t.Fatal("upgrade missed the pending producer")
		default:
		}
		close(release)
		if !<-done {
			t.Fatal("the conversation did not reach disk")
		}
		d.conversations.add(Conversation{Harness: "example", ID: "abc", EndedAt: 1})
		d.conversations.file.wait()
		var log conversationLog
		if got, ok := log.find("example", "abc"); !ok || got.EndedAt != 2 {
			t.Fatalf("older conversation replaced the newer one: %+v", got)
		}
	})
}

func TestFailedSavesDoNotConfirmPauseForgetOrDiscard(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "crew")
	client := dialVerb(t, sp)
	d.conversations.add(Conversation{ID: "old", Harness: "example"})
	if _, _, err := d.outbox.enqueue(outboxEntry{Host: "build", Session: "far", Params: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	if !d.waitSaves() {
		t.Fatal("could not seed files")
	}
	for _, f := range []*fileSaver{&d.dispatch.file, &d.conversations.file, &d.outbox.file} {
		f.mu.Lock()
		f.write = func(string, []byte) error { return errors.New("disk full") }
		f.mu.Unlock()
	}
	mustRefuse(t, callVerb(t, client, "set-task-dispatch", map[string]any{"session": "crew", "action": "pause"}), ErrVerbCommandFailed, "pause")
	mustRefuse(t, callVerb(t, client, "forget-conversation", map[string]any{"id": "old"}), ErrVerbCommandFailed, "forget")
	item := hubOutboxItem(t, d)
	nonce := attachTUI(t, sp, "crew").HumanNonce()
	mustRefuse(t, callVerb(t, client, "dismiss-attention", map[string]any{"id": item["id"], "human_nonce": nonce}), ErrVerbCommandFailed, "discard")
}

func TestUpgradeIncludesEndNoticesAndDetectsLateMail(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "crew")
	lead := PaneRef{Window: sess.GetState().Windows[0].ID}
	if _, _, err := sess.ApplyAgentReport(lead.Window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: "antigravity"}); err != nil {
		t.Fatal(err)
	}
	end := agentEnd{session: "crew", window: "worker", name: "worker", why: "exited"}
	d.ends.add(newsLead{ref: lead}, time.Now(), []agentEnd{end}, childNews{})
	before := d.agents.highestID()
	if d.mailUnchanged(before) {
		t.Fatal("an upgrade missed a pending end notice")
	}
	d.flushAgentEnds()
	snapshot := d.agents.handoffState()
	if d.mailUnchanged(before) || !d.mailUnchanged(snapshot.NextID) {
		t.Fatal("the upgrade did not detect mail after capture")
	}
	adopted := newAgentBus()
	adopted.restore(snapshot, nil)
	if _, ok := adopted.firstUnread(sess.ID, lead.Window, 0); !ok {
		t.Fatal("the new daemon missed the end notice")
	}
}

func warns(res map[string]any, what, lost string) bool {
	warning, _ := res["warning"].(string)
	return strings.HasPrefix(warning, what) && strings.Contains(warning, "Not saved: ") && strings.Contains(warning, lost)
}
