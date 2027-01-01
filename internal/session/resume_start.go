package session

import (
	"cmp"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/google/uuid"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"tuios.dev/vt"
)

const (
	resumePromptWait = 2 * time.Second
	resumeProof      = 15 * time.Second
	resumeProofPoll  = 200 * time.Millisecond

	resumeNewPaneCols = 80
)

type paneLine struct {
	mu      sync.Mutex
	touched bool
	escape  byte
	ended   bool
	openAt  time.Time
	watch   atomic.Pointer[func()]
}

type handoffLine struct {
	Known   bool
	Touched bool
	Escape  byte
	Ended   bool
	OpenAt  time.Time
}

func (l *paneLine) note(data []byte, ran, now time.Time) {
	if len(data) == 0 || isFocusReport(data) || isMouseReport(data) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.touched = true
	l.escape = inputEscape(l.escape, data)
	if l.ended && ran.After(l.openAt) {
		l.openAt = time.Time{}
	}
	if l.openAt.IsZero() && string(data) == "\r" {
		return
	}
	l.openAt, l.ended = now, submitsDraft(data)
}

func (l *paneLine) read() (touched, ended bool, openAt time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.touched, l.ended, l.openAt
}

func (l *paneLine) handoffState() handoffLine {
	l.mu.Lock()
	defer l.mu.Unlock()
	return handoffLine{Known: true, Touched: l.touched, Ended: l.ended, OpenAt: l.openAt, Escape: l.escape}
}

func (l *paneLine) restore(h handoffLine, now time.Time) {
	if !h.Known {
		h = handoffLine{Touched: true, OpenAt: now}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.escape = h.Escape
	l.touched, l.ended, l.openAt = h.Touched, h.Ended, h.OpenAt
}

func (l *paneLine) changed() {
	if f := l.watch.Load(); f != nil {
		go (*f)()
	}
}

type promptRead struct {
	untouched bool
	empty     bool
	soon      bool
}

func (p *PTY) readPrompt() promptRead {
	touched, ended, openAt := p.line.read()
	ready, ran, shown := p.shell.promptTimes()
	r := promptRead{untouched: !touched}
	switch {
	case !ready:
		r.soon = !touched && !p.shellSettled()
	case openAt.IsZero(), ended && ran.After(openAt):
		r.empty = true
	case shown.After(openAt):
		if !p.quietFor(resumeShellQuiet) {
			r.soon = true
			break
		}
		r.empty = p.promptBlank()
	}
	return r
}

func (p *PTY) quietFor(d time.Duration) bool {
	last := min(p.LastOutput(), quietEpoch.UnixNano())
	if tick := p.outputTick.Load(); tick != 0 {
		last = tick
	}
	return last > 0 && time.Duration(quietTick(time.Now())-last) >= d
}

func (p *PTY) shellSettled() bool {
	return !p.expectsMarks && !p.ShellFacts().Seen && p.quietFor(resumeShellQuiet)
}

func (p *PTY) promptBlank() bool {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	if p.terminal == nil {
		return false
	}
	list := p.terminal.SemanticMarkers()
	if list == nil {
		return false
	}
	marks := list.Markers()
	if len(marks) == 0 || marks[len(marks)-1].Type != vt.MarkerCommandStart {
		return false
	}
	m, at := marks[len(marks)-1], p.terminal.CursorPosition()
	if m.AbsLine-p.terminal.ScrollbackLen() != at.Y || m.Col != at.X {
		return false
	}
	mci, _ := p.terminal.(mainCellIntoTerminal)
	var scratch uv.Cell
	cell := readMainCell(p.terminal, mci, at.X, at.Y, &scratch)
	return cell == nil || cell.Content == "" || cell.Content == " "
}

func (d *Daemon) settledPrompt(pty *PTY) promptRead {
	deadline := time.Now().Add(resumePromptWait)
	for {
		r := pty.readPrompt()
		if !r.soon || pty.IsExited() || !time.Now().Before(deadline) || !d.pauseResumes(resumePromptPoll) {
			return r
		}
	}
}

func (r promptRead) takesLine(p *PTY) bool {
	return r.empty || r.untouched && p.shellSettled()
}

func (p *PTY) writeAtPrompt(line string) (bool, error) {
	p.deliveryHold.wait()
	p.inputMu.Lock()
	defer p.inputMu.Unlock()
	if p.pty == nil || !p.readPrompt().takesLine(p) {
		return false, nil
	}
	data := []byte(line + "\r")
	p.noteLine(data)
	_, err := p.pty.Write(data)
	return true, err
}

func (p *PTY) noteLine(data []byte) {
	_, ran, _ := p.shell.promptTimes()
	p.line.note(data, ran, time.Now())
	p.line.changed()
}

func (d *Daemon) startsInPlace(pty *PTY, plan *resumePlan) bool {
	own := plan.protocol != "" || plan.program == nil && resumeLaunchOf(plan.window) != nil
	touched, _, _ := pty.line.read()
	return own && !touched
}

func (d *Daemon) takesResumeLine(pty *PTY, plan *resumePlan) bool {
	return plan.protocol == "" && d.settledPrompt(pty).takesLine(pty)
}

var errResumeTouched = errors.New("the prompt of the pane can hold text")

func (d *Daemon) openResumeRow(it AttentionItem) {
	d.attention.openResume(it)
	sess := d.manager.GetSession(it.Session)
	if sess == nil {
		return
	}
	w, ok := findWindowStatePtr(sess.GetState(), it.Window)
	if !ok {
		return
	}
	pty := sess.GetPTY(w.PTYID)
	if pty == nil {
		return
	}
	look := func() {
		if !d.attention.resumeOpen(it.Session, it.Window) {
			pty.line.watch.Store(nil)
			return
		}
		r := pty.readPrompt()
		for r.soon && d.pauseResumes(resumeShellQuiet) {
			r = pty.readPrompt()
		}
		d.attention.setResumeItem(it.Session, it.Window, func(it *AttentionItem) bool {
			was := it.NewPane
			it.NewPane = !r.untouched && !r.empty && !pty.IsExited()
			return it.NewPane != was
		})
	}
	pty.line.watch.Store(&look)
	if touched, _, _ := pty.line.read(); touched {
		look()
	}
}

func (d *Daemon) resumeInNewPane(sess *Session, plan *resumePlan) (resumePlan, error) {
	release, ok := d.pipes.tryHold("An agent is starting")
	if !ok {
		return *plan, errResumeGone
	}
	defer release()
	old := plan.window
	fresh := *old
	fresh.ID = uuid.NewString()
	side := layout.SideRight
	if pty := sess.GetPTY(old.PTYID); pty != nil {
		if cols, _ := pty.Size(); cols < 2*resumeNewPaneCols {
			side = layout.SideDown
		}
	}
	opts := NewWindowOptions{
		Title: old.Title, Name: old.CustomName, Cwd: firstNonEmpty(old.Cwd, sess.windowStartDir(old.ID)),
		Workspace: old.Workspace, id: fresh.ID, agentStart: old.AgentStart.idle(false),
		Split: &SplitPlacement{Target: old.ID, Side: side, Place: !d.hasTUIClient(sess)},
	}
	undo := func() {}
	if plan.program != nil {
		if !d.takeProgram(sess, plan) {
			return *plan, errResumeNothing
		}
		bin, path, remove, err := d.programResumeFile(plan.program)
		if err != nil {
			d.offerProgram(sess, old.ID, plan.program)
			return *plan, err
		}
		opts.Command = []string{bin, resumeProgramCommand, path}
		undo = func() { remove(); d.offerProgram(sess, old.ID, plan.program) }
	} else {
		a, err := d.resumeArgsOf(sess.Name(), &fresh)
		if err != nil {
			return *plan, err
		}
		opts.Command = a.argv
		if plan.protocol == "" {
			opts.direct = resumedDirect(a.argv[0], old)
			opts.direct.launch, opts.direct.flags = old.AgentLaunch, old.AgentFlags
		}
		opts.launch = old.AgentLaunch
	}
	added := make(chan struct{})
	defer close(added)
	if plan.protocol != "" {
		d.markProtocolPane(fresh.ID, plan.protocol)
		undo = func() { d.unmarkProtocolPane(fresh.ID) }
	}
	protocol := plan.protocol != ""
	paneID := fresh.ID
	onExit := func(id string) {
		<-added
		if protocol {
			d.protocolPTYExited(sess, paneID, id)
		}
		d.notifyPTYClosed(sess.ID, id)
	}
	opener := d.openerAgain(*old)
	win, err := d.startWindow(opener, sess, opts, onExit)
	if errors.Is(err, errSplitNotTiled) {
		opts.Split = nil
		win, err = d.startWindow(opener, sess, opts, onExit)
	}
	if err != nil {
		undo()
		return *plan, err
	}
	if plan.program == nil {
		err = sess.mutateState(func(st *SessionState) error {
			to, err := findWindowStateIndex(st.Windows, win.ID)
			if err != nil {
				return err
			}
			st.Windows[to].AgentSessionID, st.Windows[to].AgentSessionHarness = old.AgentSessionID, old.AgentSessionHarness
			if from, err := findWindowStateIndex(st.Windows, old.ID); err == nil && st.Windows[from].AgentSessionID == old.AgentSessionID {
				w := &st.Windows[from]
				w.AgentSessionID, w.AgentSessionHarness, w.AgentFlags, w.AgentLaunch = "", "", nil, nil
				w.AgentLastActivity, w.AgentActivityAt = "", 0
				w.CustomName, w.Title = "", ""
			}
			return nil
		})
		if err != nil {
			return *plan, err
		}
	}
	d.attention.closeResume(sess.Name(), old.ID, AttentionClosedResolved)
	if plan.program == nil {
		d.noteAgentStarted(sess, win.ID)
	}
	out := *plan
	out.window, out.newPane = &win, true
	return out, nil
}

func resumedDirect(program string, w *WindowState) *directAgent {
	return &directAgent{Program: program, Led: w.AgentLaunch != nil && w.AgentLaunch.Led, Resumed: time.Now()}
}

func (a *directAgent) noteEnd(now time.Time) {
	if a != nil && !a.Resumed.IsZero() && now.Sub(a.Resumed) < resumeProof {
		a.NoStart = true
	}
}

func (p *PTY) neverStarted() bool {
	return p.keepOpen != nil && p.keepOpen.direct != nil && endedBadly(p) && p.keepOpen.direct.NoStart
}

func noStartWords(code int) string {
	if code < 0 {
		return "it did not start"
	}
	return "it did not start (exit status " + strconv.Itoa(code) + ")"
}

func (d *Daemon) watchTypedResume(sess *Session, pty *PTY, before *WindowState, seq uint64) {
	left := false
	for deadline := time.Now().Add(resumeProof); time.Now().Before(deadline); {
		if !d.pauseResumes(resumeProofPoll) || pty.IsExited() {
			return
		}
		code := -1
		var at int64
		switch facts := pty.ShellFacts(); {
		case facts.Seen && facts.CommandSeq == seq:
			continue
		case facts.Seen:
			if facts.LastExit != nil {
				code = *facts.LastExit
				if facts.CommandSeq == seq+1 && !facts.LastAt.IsZero() {
					at = facts.LastAt.UnixNano()
				}
			}
		case !shellHoldsForeground(pty, before):
			left = true
			continue
		case !left && time.Until(deadline) > resumeProof-resumePromptWait:
			continue
		}
		if code == 0 || code == exitInterrupted {
			sess.setStartIdle(before, true)
			return
		}
		d.reopenResume(sess, before, code, at)
		return
	}
}

func (d *Daemon) reopenResume(sess *Session, before *WindowState, code int, at int64) {
	back := *before
	err := sess.mutateState(func(st *SessionState) error {
		idx, err := findWindowStateIndex(st.Windows, before.ID)
		if err != nil {
			return err
		}
		w := &st.Windows[idx]
		if w.PTYID != before.PTYID || w.AgentSessionID != before.AgentSessionID || w.AgentSessionHarness != before.AgentSessionHarness {
			return errResumeChanged
		}
		if code < 0 && sess.agentClaims[w.ID].source == AgentSourceReport {
			return errResumeChanged
		}
		w.AgentLaunch, w.AgentFlags, w.AgentStart = before.AgentLaunch, before.AgentFlags, before.AgentStart
		back = *w
		return nil
	})
	if err == nil {
		d.agentEndedAt(sess, &back, noStartWords(code), false, at)
	}
}

func (d *Daemon) offerProgram(sess *Session, window string, sp *SavedProgram) {
	d.programOffers.put(window, sp)
	if w, ok := findWindowStatePtr(sess.GetState(), window); ok {
		if pty := sess.GetPTY(w.PTYID); pty != nil {
			pty.offered.Store(sp)
		}
	}
}

func (d *Daemon) takeProgram(sess *Session, plan *resumePlan) bool {
	if !d.programOffers.take(plan.window.ID, plan.program) {
		return false
	}
	if pty := sess.GetPTY(plan.window.PTYID); pty != nil {
		pty.offered.Store(nil)
	}
	return true
}

func (d *Daemon) dropOfferedProgram(it AttentionItem) {
	sess := d.manager.GetSession(it.Session)
	if sess == nil {
		return
	}
	if w, ok := findWindowStatePtr(sess.GetState(), it.Window); ok {
		if pty := sess.GetPTY(w.PTYID); pty != nil {
			pty.offered.Store(nil)
		}
	}
}

func (d *Daemon) resumeKept(it AttentionItem) bool {
	sess := d.manager.GetSession(it.Session)
	if sess == nil || it.Host != "" || d.resumeAgents == resumeModeOff {
		return false
	}
	w, ok := findWindowStatePtr(sess.GetState(), it.Window)
	if !ok || it.AgentSessionID == "" {
		return ok && d.programOffers.get(it.Window) != nil
	}
	pty := sess.GetPTY(w.PTYID)
	return w.AgentSessionID == it.AgentSessionID && (!agentWasLive(w) || pty != nil && pty.IsExited())
}

func (d *Daemon) continueResumes() {
	items, _, _ := d.attention.list(attentionQuery{kinds: map[string]bool{AttentionResume: true}})
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		return cmp.Or(strings.Compare(a.Session, b.Session), strings.Compare(a.Name, b.Name)) < 0
	})
	for _, it := range items {
		if it.Host != "" {
			continue
		}
		d.openResumeRow(it)
		if it.WaitsFor == "" {
			continue
		}
		d.attention.setResumeWait(it.Session, it.Window, "")
		sess := d.manager.GetSession(it.Session)
		if sess == nil {
			continue
		}
		plan, err := d.planResume(sess, it.Window)
		if err != nil || plan.program != nil {
			continue
		}
		o, ok := d.recordedOffer(sess.Name(), plan.window)
		if now := d.resumeItem(o); !ok || now.Summary != it.Summary || len(now.RiskyFlags) != len(it.RiskyFlags) {
			continue
		}
		d.queueResumeAs(resumeJob{session: sess.Name(), window: it.Window, argv: plan.argv}, true)
	}
}

func (a *attentionStore) setResumeItem(sessionName, window string, set func(*AttentionItem) bool) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.byKey[attentionKey(AttentionResume, sessionName, window, 0)]
	if !ok {
		return false
	}
	it := a.items[id]
	if !set(it) {
		return true
	}
	a.rev++
	it.Seq = a.rev
	a.publish(attentionEvent(AttentionUpdated, *it))
	a.changedLocked()
	return true
}

func (a *attentionStore) joinResumes(batch string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, id := range a.sortedIDsLocked() {
		if it := a.items[id]; it.Kind == AttentionResume && it.Host == "" && it.Batch != "" && it.Batch != batch {
			a.rev++
			it.Batch, it.Seq = batch, a.rev
			a.publish(attentionEvent(AttentionUpdated, *it))
		}
	}
	a.changedLocked()
}
