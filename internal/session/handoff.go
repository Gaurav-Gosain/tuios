package session

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
	"tuios.dev/vt"
)

// HandoffVersion is the manifest version this build writes, and
// MinHandoffVersion the oldest it reads. Move HandoffVersion if either image
// cannot read the other's records without losing required state.
//
// Version 1 is two formats: v0.11.1 wrote the daemon record as gob, and later
// builds wrote it as JSON under the same number. Version 2 is the JSON one,
// and no build reads version 1 any more.
//
// Version 3 added the daemon record's keeper. A version 2 manifest reads with
// no keeper, which is what a version 2 image started, so MinHandoffVersion
// stays at 2.
//
// Version 4 added the window settings and records versions 2 and 3 dropped: a
// pane's close_on_exit; a session's creation and last activity, workspace
// return and report colours; and the daemon's plugin panes, protocol panes,
// pane creators and moved windows. See docs/design/live-handoff.md, section
// 7.3. An older manifest reads with each of them empty, which is what an
// older image adopted, so MinHandoffVersion stays at 2. An image of version
// 3 or older refuses a version 4 manifest, and its preflight answer says so
// before anything pauses.
//
// Version 5 carries unsaved attention items and review notes. Older images
// would silently discard these fields and load stale files.
//
// Agent news is optional in version 5. Before handoff, urgent notices go to
// the mailbox or the saved outbox. An older reader can lose a routine finish
// notice held while its turn is still open. It uses AgentStateAt to detect
// silence, so a working agent carries its latest activity there. New readers
// restore the separate state and activity times from Working.
//
// Older history is optional in version 5. The pane still carries the newest
// 1000 rows and their mark coordinates. History indexes compressed pages
// beyond the end record, after space for every regular record at its maximum
// size. The gap is sparse. An older reader stops at the end record. A fallback
// or keeper can read the pages from the same descriptor, even on a downgrade.
const (
	HandoffVersion    = 5
	MinHandoffVersion = 2
)

// UnreportedHandoffVersion is the manifest version of a daemon that has
// daemon-upgrade and sends no handoff field in its hello reply. Every release
// of that kind, v0.13.0 to v0.13.3, writes version 3.
const UnreportedHandoffVersion = 3

// ErrHandoffUnsupported is a platform with no live handoff. Its message is
// built when it is shown, so the restart-server it names carries the --server
// of the daemon or command that returns it.
var ErrHandoffUnsupported error = handoffUnsupported{}

type handoffUnsupported struct{}

func (handoffUnsupported) Error() string {
	return "live upgrade is not supported on this platform. " + restartAdvice()
}

var (
	errHandoffBusy       = errors.New("a live upgrade is already running")
	errHandoffEmbedded   = errors.New("this daemon runs inside another program (tuios-web or the SSH server), and replacing its image would replace that program")
	errHandoffHostedOpen = errors.New("a live upgrade of this daemon is running. Try again once it is done")
)

const handoffQuiesceTimeout = 10 * time.Second

const handoffCommitTimeout = 5 * time.Second

const handoffWorkers = 8

type handoffRequest struct {
	binary         string
	pinned         *fileID
	shownExited    []string
	holdAfterWrite time.Duration
	inWindow       func()
	afterCheck     func()
	copyRoute      bool
}

// ErrThingHolds reports that the replacement daemon would lose a hold.
var ErrThingHolds = errors.New("the selected version cannot keep a hold on a checkout, file or phone. Wait for the hold to end or select a newer version")

type handoffRun struct {
	d             *Daemon
	req           handoffRequest
	bin           handoffBinary
	prev          *prevBinary
	file          *os.File
	history       *historyStore
	legacyOmitted int64
	fds           []int
	undo          []func()

	mu    sync.Mutex
	state int
	timer *time.Timer

	needsReceipts   bool
	needsLegacy     bool
	needsThingHolds bool
	panes           int
	mailID          uint64
	manifestBytes   int64
	closedRemote    []string
	started         time.Time
	stats           HandoffStats
}

// HandoffStats is what a live handoff measured. The image that hands off
// fills in its half and carries it in the manifest; the image that adopts
// adds the other half.
type HandoffStats struct {
	// From is the build the panes were handed over by.
	From  string `json:"from"`
	Panes int    `json:"panes"`
	// Binary is the path the upgrade ran, as the clients it closed were told.
	Binary string `json:"binary,omitempty"`
	// ManifestBytes is the size of the manifest.
	ManifestBytes int64 `json:"manifest_bytes"`
	// HistoryBytes counts the optional pages. HistoryOmitted counts rows the reader could not restore.
	HistoryBytes   int64 `json:"history_bytes,omitempty"`
	HistoryOmitted int64 `json:"history_omitted,omitempty"`
	// PreflightMS is the run of the new binary before anything paused.
	PreflightMS float64 `json:"preflight_ms"`
	// QuiesceMS is stopping every pane, and CaptureMS writing the manifest.
	QuiesceMS float64 `json:"quiesce_ms"`
	CaptureMS float64 `json:"capture_ms"`
	// PendingMax and PendingTotal are the bytes the kernel held unread in
	// the panes' PTYs once they stopped: what the programs wrote meanwhile,
	// which the new image reads. PendingMax is the most for one pane.
	PendingMax   int `json:"pending_max"`
	PendingTotal int `json:"pending_total"`
	// StoppedAt is when the first pane stopped, in Unix nanoseconds.
	StoppedAt int64 `json:"stopped_at"`

	// ApplyMS is rebuilding every pane's emulator in the new image.
	// ApplyHeapStart, ApplyPeakHeapInuse and ApplyHeapEnd are the heap in
	// use before, at its most during, and after it, with the manifest read.
	ApplyMS            float64 `json:"apply_ms,omitempty"`
	ApplyHeapStart     uint64  `json:"apply_heap_start,omitempty"`
	ApplyPeakHeapInuse uint64  `json:"apply_peak_heap_inuse,omitempty"`
	ApplyHeapEnd       uint64  `json:"apply_heap_end,omitempty"`
	// PausedMS is from the first pane stopping to every pane reading again.
	PausedMS float64 `json:"paused_ms,omitempty"`
	// Fallback says the new image could not adopt the panes, and the
	// previous binary did.
	Fallback bool `json:"fallback,omitempty"`
	// Recovered says the new image died before it was up, and the keeper
	// started the previous binary in its place, with a pid of its own.
	Recovered bool `json:"recovered,omitempty"`
}

type handoffPaneRef struct {
	sess   *Session
	pty    *PTY
	window string
	staged stagedHistory
}

func handoffDir() string {
	return filepath.Join(getResurrectionDir(), "handoff")
}

func (d *Daemon) prepareHandoff(req handoffRequest) (*handoffRun, error) {
	if err := d.handoffRefusal(); err != nil {
		return nil, err
	}
	if !d.handoffMu.TryLock() {
		return nil, errHandoffBusy
	}
	run := &handoffRun{d: d, req: req, started: time.Now()}
	run.stats.From = d.version
	prev, err := d.checkPrevBinary()
	if err != nil {
		d.handoffMu.Unlock()
		return nil, err
	}
	run.prev = prev
	t0 := time.Now()
	if run.bin, err = preflightBinary(req.binary, preflightOpts{afterCheck: req.afterCheck, copy: req.copyRoute}); err != nil {
		d.handoffMu.Unlock()
		return nil, err
	}
	run.stats.PreflightMS = msSince(t0)
	if req.pinned != nil && run.bin.file != *req.pinned {
		run.bin.close()
		d.handoffMu.Unlock()
		return nil, errBinaryReplaced(run.bin.path)
	}
	if !run.bin.accepts.QueueReceipts && d.needsQueueReceipts() {
		run.bin.close()
		d.handoffMu.Unlock()
		return nil, errQueueReceipts
	}
	if !run.bin.accepts.QueueWarnings && d.attention.needsQueueWarnings() {
		run.bin.close()
		d.handoffMu.Unlock()
		return nil, errQueueWarnings
	}
	if !run.bin.accepts.LegacyQueue && needsLegacyQueue(d.queue.sent.handoff()) {
		run.bin.close()
		d.handoffMu.Unlock()
		return nil, errLegacyQueue
	}
	err = run.chooseFallback()
	if err == nil {
		err = run.prepare()
	}
	if err != nil {
		run.bin.close()
		run.putBack()
		d.handoffMu.Unlock()
		return nil, err
	}
	run.timer = time.AfterFunc(handoffCommitTimeout, func() {
		if run.abandon() {
			logPrintf("Live upgrade abandoned: it was not committed within %s", handoffCommitTimeout)
		}
	})
	return run, nil
}

func (r *handoffRun) chooseFallback() error {
	prev, err := r.prev.startable()
	if err == nil && prev != r.prev {
		r.prev = prev
		r.undo = append(r.undo, func() { _ = prev.open.Close() })
	}
	return err
}

func (r *handoffRun) prepare() error {
	d := r.d
	f, err := newHandoffFile(handoffDir())
	if err != nil {
		return errfmt.Errorf("making the handoff manifest: %w", err)
	}
	r.file = f
	r.undo = append(r.undo, func() { _ = f.Close() })
	staged := r.stageHistories()
	savesBy := time.Now().Add(slowDiskWait)
	r.undo = append(r.undo, d.syncAgain)
	if err := d.savesReadyForUpgrade(savesBy); err != nil {
		return err
	}

	if !d.outbox.pause() {
		return errors.New("mail delivery is in progress. Try the live upgrade again after delivery")
	}
	r.undo = append(r.undo, d.outbox.resume)
	d.pauseAccepting()
	r.undo = append(r.undo, d.resumeAccepting)

	r.undo = append(r.undo, func() { d.queue.open(d) })
	d.queue.shut(queueTypingWait)

	d.verifies.hold(verifyWaitDelay + time.Second)
	r.undo = append(r.undo, func() {
		d.verifies.release()
		for _, sess := range d.manager.AllSessions() {
			d.resumeVerifies(sess)
		}
	})
	d.plugins.runner.Pause()
	if what := d.pipes.first(); what != "" {
		d.plugins.runner.Resume()
		return pipeRefusal(what)
	}
	d.plugins.stop()
	d.fleet.stop()
	d.drainHostRelays(relayDrainWait)
	if d.federation != nil {
		d.federation.Stop()
	}
	d.awake.stop()
	d.stopRexBridge()
	d.stopRexDirectory()
	if d.hooks != nil {
		d.hooks.WaitTimeout(hookDrainTimeout)
	}
	r.undo = append(r.undo, func() {
		d.resumeRexBridge()
		d.resumeRexDirectory()
		if d.federation != nil {
			d.federation.Resume(d.ctx)
		}
		d.fleet.start(d.ctx)
		d.plugins.restart()
		d.awake.start(d.ctx)
	})

	r.undo = append(r.undo, d.requests.open)
	d.requests.shut(requestDrainWait)

	shut := map[*PTY]bool{}
	shutAll := func() {
		for _, sess := range d.manager.AllSessions() {
			for _, p := range sess.allPTYs() {
				if !shut[p] {
					p.reap.shut()
					shut[p] = true
				}
			}
		}
	}
	shutAll()
	r.undo = append(r.undo, func() {
		for p := range shut {
			p.reap.open()
		}
	})
	if !d.manager.paneLife.lockForUpgrade() {
		return errors.New("a pane is starting or stopping. Try the live upgrade again when the pane is ready")
	}
	r.undo = append(r.undo, d.manager.paneLife.Unlock)
	shutAll()
	if err := d.handoffRefusal(); err != nil {
		return err
	}
	if what := d.pipes.shut(); what != "" {
		return pipeRefusal(what)
	}
	r.undo = append(r.undo, d.pipes.open)

	if n := d.shutHostedPanes(); n > 0 {
		return hostedRefusal(n)
	}
	r.undo = append(r.undo, d.openHostedPanes)

	if !r.bin.accepts.ThingHolds && d.holds.needsThingHolds() {
		return ErrThingHolds
	}
	d.stopRecordings("daemon upgrade")
	d.stopPipes("daemon upgrade")

	closed, err := closeExitedRemotes(d.manager.AllSessions(), r.req.shownExited)
	if err != nil {
		return err
	}
	r.closedRemote = closed

	sessions := d.manager.AllSessions()
	for _, sess := range sessions {
		sess.holdReportColors()
	}
	r.undo = append(r.undo, func() {
		for _, sess := range sessions {
			sess.releaseReportColors()
		}
	})
	var refs []handoffPaneRef
	for _, sess := range sessions {
		for _, w := range sess.GetState().Windows {
			if w.PTYID == "" {
				continue
			}
			p := sess.GetPTY(w.PTYID)
			if p == nil {
				continue
			}
			if p.host != "" {
				return remotePaneRefusal(sessions)
			}
			refs = append(refs, handoffPaneRef{sess: sess, pty: p, window: w.ID, staged: staged[p]})
		}
	}
	r.panes = len(refs)

	hold := r.keptDescriptors(refs)
	bin := keeperBinary(r.prev, hold)
	restore := append([]string{bin}, d.handoffArgs(fdNum(f))...)
	k, err := startKeeper(bin, hold, restore)
	if err != nil {
		return errfmt.Errorf("starting the handoff keeper: %w", err)
	}
	d.setKeeper(k)
	r.undo = append(r.undo, d.releaseKeeper)

	if err := d.savesReadyForUpgrade(savesBy); err != nil {
		return err
	}

	if historyOffset(len(sessions), len(refs)) > r.history.start {
		_ = f.Truncate(0)
		r.history = newHistoryStore(f, len(sessions), len(refs))
		for i := range refs {
			refs[i].staged = stagedHistory{}
		}
	}
	r.history.deadline = time.Now().Add(handoffQuiesceTimeout)
	ctx, cancel := context.WithTimeout(d.ctx, handoffQuiesceTimeout)
	defer cancel()
	quiesced := make([]*PTY, len(refs))
	r.undo = append(r.undo, func() {
		for _, p := range quiesced {
			if p != nil {
				p.Resume()
			}
		}
	})
	t0 := time.Now()
	r.stats.StoppedAt = t0.UnixNano()
	if err := forEachBounded(len(refs), handoffWorkers, func(i int) error {
		quiesced[i] = refs[i].pty
		if err := refs[i].pty.Quiesce(ctx); err != nil {
			return errfmt.Errorf("stopping pane %s: %w", shortID(refs[i].window), err)
		}
		return nil
	}); err != nil {
		return err
	}
	r.stats.QuiesceMS = msSince(t0)
	for _, ref := range refs {
		ptyspawn.ControlMaster(ref.pty.pty, func(fd int) {
			if n := pendingBytes(fd); n > 0 {
				r.stats.PendingMax = max(r.stats.PendingMax, n)
				r.stats.PendingTotal += n
			}
		})
	}

	r.undo = append(r.undo, d.resumeFinishes)
	d.flushAgentEnds()
	if !d.agents.waitForCloses(saveReplyWait) {
		return errHandoffMail
	}
	if len(d.ends.waiting()) != 0 {
		return errors.New("agent notices still need space in the outbox. Check the host connection and retry the upgrade")
	}
	if !d.prepareSavedState() {
		return d.saveRefusal()
	}
	if err := r.writeManifest(sessions, refs); err != nil {
		return errfmt.Errorf("writing the handoff manifest: %w", err)
	}
	if r.needsThingHolds && !r.bin.accepts.ThingHolds {
		return ErrThingHolds
	}
	if r.needsReceipts && !r.bin.accepts.QueueReceipts {
		return errQueueReceipts
	}
	if !r.bin.accepts.QueueWarnings && d.attention.needsQueueWarnings() {
		return errQueueWarnings
	}
	if r.needsLegacy && !r.bin.accepts.LegacyQueue {
		return errLegacyQueue
	}
	return nil
}

func msSince(t time.Time) float64 {
	return float64(time.Since(t).Microseconds()) / 1000
}

func (r *handoffRun) writeManifest(sessions []*Session, refs []handoffPaneRef) error {
	d := r.d
	mw, err := newManifestWriter(r.file)
	if err != nil {
		return err
	}
	if err := mw.json(handoffRecHeader, handoffHeader{
		Version:  HandoffVersion,
		Writer:   d.version,
		Backend:  vt.Backend,
		Sessions: len(sessions),
		Panes:    len(refs),
	}); err != nil {
		return err
	}
	for _, sess := range sessions {
		if err := mw.json(handoffRecSession, d.sessionWithWork(sess)); err != nil {
			return err
		}
	}
	t0 := time.Now()
	recs := make([][]byte, len(refs))
	fds := make([]int, len(refs))
	older := make([]int, len(refs))
	for start := 0; start < len(refs); start += handoffWorkers {
		end := min(start+handoffWorkers, len(refs))
		if err := forEachBounded(end-start, handoffWorkers, func(i int) error {
			ref := refs[start+i]
			rec, ok := ref.pty.handoffRecord(ref.sess, ref.window)
			if !ok {
				return errfmt.Errorf("pane %s has no terminal device here", shortID(ref.window))
			}
			rec.State, rec.Live = ref.pty.handoffCapture()
			if rec.State != nil {
				older[start+i] = max(0, rec.State.ScrollbackLen-handoffHistoryRows)
			}
			rec.History = r.history.finish(ref.pty, ref.staged)
			var err error
			recs[start+i], err = encodeGob(rec)
			if rec.History != nil && (err != nil || len(recs[start+i]) > handoffMaxRecord) {
				rec.History = nil
				recs[start+i], err = encodeGob(rec)
			}
			fds[start+i] = rec.FD
			return err
		}); err != nil {
			return err
		}
		for i := start; i < end; i++ {
			if err := mw.record(handoffRecPane, recs[i]); err != nil {
				return err
			}
			recs[i] = nil
			r.legacyOmitted += int64(older[i])
			r.fds = append(r.fds, fds[i])
		}
	}
	r.stats.CaptureMS = msSince(t0)
	if r.history != nil {
		r.stats.HistoryBytes = r.history.used.Load()
	}
	r.stats.Binary = r.bin.path
	r.stats.Panes = len(refs)

	mail, wakes := d.snapshotMail()
	dr := handoffDaemon{
		SocketPath:   d.manager.SocketPath(),
		Limits:       d.limitsInForce().saved(),
		Listeners:    map[string]int{},
		LockFD:       -1,
		PaneTokenKey: d.manager.paneTokenKey,
		PaneProofs:   d.manager.paneProofs,
		Events:       d.events.handoffState(),
		Mail:         mail,
		MailWakes:    wakes,
		Fallback:     r.prev.path,
		FallbackFD:   r.prev.fd(),
		Stats:        r.stats,
		FarHolds:     d.remoteHolds.far(),
		Holds:        d.holds.handoffState(),
		Buffers:      d.handoffBuffers(),
	}
	d.captureQueues(&dr)
	dr.MessageLog, _ = d.log.state()
	d.capturePendingStores(&dr)
	r.mailID = dr.Mail.NextID
	if dr.FallbackFD >= 0 {
		r.fds = append(r.fds, dr.FallbackFD)
	}
	d.handoffWindowRecords(&dr)
	r.needsReceipts = dr.needsQueueReceipts()
	r.needsLegacy = needsLegacyQueue(dr.Queue.Sent)
	r.needsThingHolds = slices.ContainsFunc(dr.Holds, func(h handoffHold) bool { return h.ID != "" })
	for name, l := range d.namedListeners() {
		var fd int
		if !listenerFD(l, func(n int) { fd = n }) {
			return errfmt.Errorf("the %s socket has no descriptor to hand over", name)
		}
		dr.Listeners[name] = fd
		r.fds = append(r.fds, fd)
	}
	if d.startLock != nil {
		dr.LockFD = fdNum(d.startLock)
		r.fds = append(r.fds, dr.LockFD)
	}
	if dr.Keeper = d.keeperRecord(); dr.Keeper.PID > 0 {
		r.fds = append(r.fds, dr.Keeper.FD)
	}
	if err := mw.json(handoffRecDaemon, dr); err != nil {
		return err
	}
	n, err := mw.finish()
	if err != nil {
		return err
	}
	r.manifestBytes = n + r.stats.HistoryBytes
	if _, err := r.file.Seek(0, 0); err != nil {
		return err
	}
	r.fds = append(r.fds, fdNum(r.file))
	return nil
}

func (d *Daemon) shutHostedPanes() int {
	d.hostedPanesMu.Lock()
	defer d.hostedPanesMu.Unlock()
	if n := len(d.hostedPanes); n > 0 {
		return n
	}
	d.hostedPanesShut = true
	return 0
}

func (d *Daemon) openHostedPanes() {
	d.hostedPanesMu.Lock()
	d.hostedPanesShut = false
	d.hostedPanesMu.Unlock()
}

func (r *handoffRun) keptDescriptors(refs []handoffPaneRef) []int {
	d := r.d
	out := []int{fdNum(r.file)}
	for _, ref := range refs {
		ptyspawn.ControlMaster(ref.pty.pty, func(fd int) { out = append(out, fd) })
	}
	for _, l := range d.namedListeners() {
		listenerFD(l, func(fd int) { out = append(out, fd) })
	}
	if d.startLock != nil {
		out = append(out, fdNum(d.startLock))
	}
	if fd := r.prev.fd(); fd >= 0 {
		out = append(out, fd)
	}
	return out
}

func (d *Daemon) namedListeners() map[string]net.Listener {
	out := map[string]net.Listener{}
	for name, l := range map[string]net.Listener{
		"main": d.listener, "link": d.linkListener, "link-human": d.linkHumanListener, "herdr": d.herdrListener,
	} {
		if l != nil {
			out[name] = l
		}
	}
	return out
}

func (r *handoffRun) commit() error {
	r.mu.Lock()
	if r.state != 0 {
		r.mu.Unlock()
		return errors.New("the live upgrade was abandoned before it could be committed")
	}
	r.state = 1
	r.mu.Unlock()
	r.timer.Stop()
	d := r.d

	if r.req.holdAfterWrite > 0 {
		time.Sleep(r.req.holdAfterWrite)
	}
	if !r.bin.stillThere() {
		if r.req.pinned != nil {
			r.bin.close()
			r.putBack()
			d.handoffMu.Unlock()
			return errBinaryReplaced(r.bin.path)
		}
		bin, err := preflightBinary(r.bin.path, preflightOpts{copy: r.req.copyRoute})
		r.bin.close()
		if err != nil {
			r.putBack()
			d.handoffMu.Unlock()
			return err
		}
		r.bin = bin
	}
	var late error
	if r.needsThingHolds && !r.bin.accepts.ThingHolds {
		late = ErrThingHolds
	} else if r.needsReceipts && !r.bin.accepts.QueueReceipts {
		late = errQueueReceipts
	} else if !r.bin.accepts.QueueWarnings && d.attention.needsQueueWarnings() {
		late = errQueueWarnings
	} else if r.needsLegacy && !r.bin.accepts.LegacyQueue {
		late = errLegacyQueue
	} else if !d.requiredSavesReady(time.Now().Add(saveReplyWait)) {
		late = d.saveRefusal()
	} else if !r.bin.accepts.AgentNews && !d.outbox.legacyNewsReady() {
		late = errors.New("the previous version cannot send all queued notices. Wait for delivery or select a newer version")
	} else if !d.mailUnchanged(r.mailID) {
		late = errHandoffMail
	} else if !d.log.handOver(time.Now().Add(saveReplyWait)) {
		late = slowDiskRefusal([]string{messageLogWhat})
	}
	if late != nil {
		r.bin.close()
		r.putBack()
		d.handoffMu.Unlock()
		return late
	}
	if !r.bin.accepts.HistoryPages && r.legacyOmitted > 0 {
		LogBasic("The selected version skips %d older history rows.", r.legacyOmitted)
	}
	d.closeClientsForHandoff(r.bin.accepts.Version, r.bin.path)

	argv := append([]string{r.bin.path}, d.handoffArgs(fdNum(r.file))...)
	logPrintf("Live upgrade: exec %s with %d panes (manifest %d bytes, stopped %s)", r.bin.path, r.panes, r.manifestBytes, time.Since(r.started).Round(time.Millisecond))
	path := r.bin.execTarget()
	worktree.RemoveTemp(tempRemoveWait)
	waitPaneGraces()
	d.manager.warm.Close()
	err := execHandoff(path, argv, withOldCopies(withoutEnv(os.Environ(), handoffFallbackEnv)), r.fds, r.req.inWindow)
	LogError("Live upgrade: exec %s failed, the daemon carries on: %v", r.bin.path, err)
	d.manager.warm.reopen()
	r.bin.close()
	r.putBack()
	d.handoffMu.Unlock()
	return errfmt.Errorf("exec %s: %w", r.bin.path, err)
}

func (r *handoffRun) abandon() bool {
	r.mu.Lock()
	if r.state != 0 {
		r.mu.Unlock()
		return false
	}
	r.state = 2
	r.mu.Unlock()
	r.bin.close()
	r.putBack()
	r.d.handoffMu.Unlock()
	return true
}

func (r *handoffRun) callerLeft() {
	if r.abandon() {
		LogBasic("Live upgrade abandoned: the caller left before the answer")
	}
}

func (r *handoffRun) putBack() {
	for i := len(r.undo) - 1; i >= 0; i-- {
		r.undo[i]()
	}
	r.undo = nil
}

func handoffWallTime(tick int64, now time.Time) int64 {
	if tick == 0 {
		return 0
	}
	return now.Add(quietTime(tick).Sub(now)).UnixNano()
}

func (s *Session) handoffRecord() handoffSession {
	st := s.liveState(false)
	st.SaysGrantsBy = true
	rec := handoffSession{
		Crew:            s.crew.snapshot(),
		CrewBegan:       s.crew.starts(),
		CrewMarks:       s.crew.states(),
		State:           st,
		ID:              s.ID,
		StartDir:        s.StartDir(),
		WindowStartDirs: make(map[string]string, len(st.Windows)),
	}
	for _, w := range st.Windows {
		if dir := s.windowStartDir(w.ID); dir != "" {
			rec.WindowStartDirs[w.ID] = dir
		}
	}
	if used := s.LastUsed(); !used.IsZero() {
		rec.LastUsed = used.UnixNano()
	}
	rec.Created = s.Created.UnixNano()
	rec.LastActive = s.LastActive().UnixNano()
	s.stateMu.RLock()
	now := time.Now()
	for i, w := range st.Windows {
		h, c, g := s.agentHarnessPIDs[w.ID], s.agentClaims[w.ID], s.agentSharedGuards[w.ID]
		turn, hasTurn := s.agentTurns[w.ID]
		if h.pid == 0 && c.source == "" && g.owner == "" && !hasTurn {
			continue
		}
		if rec.Agents == nil {
			rec.Agents = make(map[string]handoffAgent)
		}
		a := handoffAgent{
			handoffProc: h.handoffState(), Source: c.source, Auto: c.auto, SawProcess: c.sawProcess,
			SharedHarness: g.harness, SharedOwner: g.owner, History: slices.Clone(g.history),
		}
		if w.AgentState == AgentStateWorking && c.source == AgentSourceReport && w.AgentStateAt != 0 {
			a.Working = &handoffWorking{
				StateAt: w.AgentStateAt, HeardAt: c.heardAt, WorkAt: c.workAt,
				QuietAt: handoffWallTime(c.quietAt, now), TurnAt: handoffWallTime(c.turnAt, now),
			}
			activity := max(c.heardAt, c.workAt)
			if activity == 0 && c.turnAt == 0 {
				activity = a.Working.QuietAt
			}
			st.Windows[i].AgentStateAt = max(w.AgentStateAt, activity)
		}
		if hasTurn {
			a.Turn = &handoffTurn{Since: turn.since, WorkEnd: turn.workEnd, OverJob: turn.overJob, Counted: turn.counted, ByJob: turn.byJob, None: turn.none}
		}
		rec.Agents[w.ID] = a
	}
	rec.CompletionSeen = maps.Clone(s.completionSeen)
	rec.ReturnTo = maps.Clone(s.returnTo)
	rec.Strips = maps.Clone(s.strips)
	rec.WorkspaceTrail = slices.Clone(s.workspaceTrail)
	s.stateMu.RUnlock()
	rec.Transcripts, rec.PastTranscripts = s.transcripts.handoffState()
	s.ptysMu.RLock()
	rec.ReportColors = handoffReportColors{Bg: s.reportBgHex, Fg: s.reportFgHex, Palette: s.reportPalHex}
	s.ptysMu.RUnlock()
	return rec
}

func (p *PTY) handoffRecord(sess *Session, window string) (handoffPane, bool) {
	rec := handoffPane{ID: p.ID, Session: sess.ID, Window: window, FD: -1, TTY: p.TTYName(), KeepOpen: p.keepOpen != nil, CloseOnExit: p.closeOnExit}
	if p.keepOpen != nil {
		rec.Agent = p.keepOpen.direct
	}
	if !ptyspawn.ControlMaster(p.pty, func(fd int) { rec.FD = fd }) || rec.FD < 0 {
		return rec, false
	}
	if p.proc != nil {
		rec.PID = p.proc.Pid
	}
	p.terminalMu.RLock()
	rec.Width, rec.Height = p.width, p.height
	p.terminalMu.RUnlock()
	rec.SpawnW, rec.SpawnH = p.spawnW, p.spawnH
	p.streamMu.Lock()
	rec.AskedW, rec.AskedH = p.askedW, p.askedH
	p.streamMu.Unlock()
	if code, exited := p.ExitStatus(); exited {
		rec.Exited, rec.ExitCode, rec.ExitSignal = true, code, p.ExitSignal()
		rec.ExitedAt = p.exitTime()
	}
	return rec, true
}

func (s *Session) allPTYs() []*PTY {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	out := make([]*PTY, 0, len(s.ptys))
	for _, p := range s.ptys {
		out = append(out, p)
	}
	return out
}

func forEachBounded(n, workers int, fn func(i int) error) error {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
		next  = make(chan int)
	)
	for range min(workers, n) {
		wg.Go(func() {
			for i := range next {
				if err := fn(i); err != nil {
					mu.Lock()
					if first == nil {
						first = err
					}
					mu.Unlock()
				}
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
	return first
}

var (
	errHandoffSave = errors.New("the daemon could not confirm all saves. Check the log and retry the live upgrade")
	errHandoffMail = errors.New("agent mail changed or a save is in progress. Run the live upgrade again")
)

func (d *Daemon) requiredSavesReady(deadline time.Time) bool {
	if !lockBy(&d.configMu, deadline) {
		return false
	}
	for _, sess := range d.manager.AllSessions() {
		if sess.saveFailed.Load() && !sess.persistNow() {
			return false
		}
	}
	return d.waitForSaves(deadline)
}

func (d *Daemon) prepareSavedState() bool {
	if !d.outbox.prepareNews() {
		return false
	}
	deadline := time.Now().Add(saveReplyWait)
	d.attention.submit(false)
	d.reviewNotes.submit(false)
	if !d.requiredSavesReady(deadline) {
		return false
	}
	for _, f := range []*fileSaver{&d.attention.file, &d.reviewNotes.file} {
		if f.savedBy(deadline) {
			continue
		}
		f.mu.Lock()
		path, busy := f.path, f.busy != nil
		f.mu.Unlock()
		if busy {
			LogError("TUIOS is still saving %s. The upgrade carries the unsaved data.", path)
		}
	}
	return true
}

func (d *Daemon) mailUnchanged(id uint64) bool {
	if !d.ends.sending.TryLock() {
		return false
	}
	defer d.ends.sending.Unlock()
	if len(d.ends.waiting()) != 0 || d.outbox.file.pending() {
		return false
	}
	d.agents.mu.Lock()
	defer d.agents.mu.Unlock()
	a := &d.agents.archive
	a.mu.Lock()
	defer a.mu.Unlock()
	return d.agents.pendingCloses == 0 && d.agents.nextID == id && !a.writing
}

func (d *Daemon) capturePendingStores(dr *handoffDaemon) {
	a := d.attention
	a.mu.Lock()
	if a.saveTimer != nil || a.file.pending() {
		dr.Attention = a.encodeLocked()
	}
	a.mu.Unlock()
	s := &d.reviewNotes
	s.mu.Lock()
	if s.saveTimer != nil || s.file.pending() {
		dr.ReviewNotes = s.encodeLocked()
	}
	s.mu.Unlock()
}
