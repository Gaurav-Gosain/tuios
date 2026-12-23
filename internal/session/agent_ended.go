package session

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	agentEndGather  = time.Second
	agentEndLongest = 5 * time.Second
	agentEndBatch   = 10 * time.Second

	exitInterrupted = 130
)

// AgentLaunch is what a resume needs from the first start of a pane's agent:
// the options start-agent gave it (harness.Manifest.LaunchOptions) and the
// names of the ones no resume passes. A value is replaced whole and never
// changed in place, since copies of a window share it.
type AgentLaunch struct {
	SessionID string   `json:"session_id,omitempty"`
	Harness   string   `json:"harness"`
	Options   []string `json:"options,omitempty"`
	Left      []string `json:"left,omitempty"`
	// Led says that another agent started this one.
	Led bool `json:"led,omitempty"`
	// Typed says that a resume typed the command into a shell since, so the
	// pane can run another agent by now.
	Typed bool `json:"typed,omitempty"`
}

func (d *Daemon) launchOf(hid string, argv []string, led bool) *AgentLaunch {
	if hid == "" {
		hid = d.childHarness(argv)
	}
	if len(argv) == 0 || hid == "" || d.agentMatcher.registry == nil {
		return nil
	}
	kept, left, ok := d.agentMatcher.registry.LaunchOptions(hid, argv[modeArgsAt(argv):])
	if !ok {
		return nil
	}
	return &AgentLaunch{Harness: hid, Options: kept, Left: left, Led: led}
}

type agentEnd struct {
	session, window, name string
	why                   string
	resume                bool
	risky, left           []string
}

type agentEndBatchOf struct {
	ends  []agentEnd
	first time.Time
	timer *time.Timer
}

type agentEndTable struct {
	sending  sync.Mutex
	mu       sync.Mutex
	starting map[string]bool
	leads    map[PaneRef]*agentEndBatchOf
	batch    string
	batchAt  time.Time
	closed   bool
}

func (t *agentEndTable) startWait(window string) func() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.starting == nil {
		t.starting = make(map[string]bool)
	}
	t.starting[window] = true
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		delete(t.starting, window)
	}
}

func (t *agentEndTable) starts(window string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.starting[window]
}

func (t *agentEndTable) batchOf(window string, now time.Time) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.batch == "" || now.Sub(t.batchAt) > agentEndBatch {
		t.batch = window + "-" + strconv.FormatInt(now.UnixMilli(), 36)
	}
	t.batchAt = now
	return t.batch
}

func (t *agentEndTable) add(lead PaneRef, e agentEnd, now time.Time, send func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	if t.leads == nil {
		t.leads = make(map[PaneRef]*agentEndBatchOf)
	}
	b := t.leads[lead]
	if b == nil {
		b = &agentEndBatchOf{first: now}
		b.timer = time.AfterFunc(agentEndGather, send)
		t.leads[lead] = b
	} else {
		b.timer.Reset(max(min(agentEndGather, agentEndLongest-now.Sub(b.first)), 0))
	}
	b.ends = append(b.ends, e)
}

func (t *agentEndTable) take(lead PaneRef) []agentEnd {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.leads[lead]
	if b == nil {
		return nil
	}
	b.timer.Stop()
	delete(t.leads, lead)
	return b.ends
}

func (t *agentEndTable) waiting() []PaneRef {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]PaneRef, 0, len(t.leads))
	for lead := range t.leads {
		out = append(out, lead)
	}
	return out
}

func endedBadly(p *PTY) bool {
	code, exited := p.ExitStatus()
	return p.ExitSignal() > 0 || exited && code > 0 && code != exitInterrupted
}

func endSignal(code, sig int) int {
	if sig == 0 && code > 128 && code <= 128+64 {
		return code - 128
	}
	return sig
}

func (d *Daemon) whyAgentEnded(code, sig int) string {
	n := endSignal(code, sig)
	switch {
	case n == int(syscall.SIGKILL) && d.oom.tookOne(time.Now()):
		return "the system killed it because memory ran out"
	case n == int(syscall.SIGKILL):
		return "it was killed (signal 9)"
	case n > 0:
		return "it stopped on signal " + strconv.Itoa(n) + " (" + syscall.Signal(n).String() + ")"
	}
	return "it ended with exit status " + strconv.Itoa(code)
}

func (d *Daemon) keepEndedAgent(sess *Session, p *PTY, tell bool) bool {
	if p == nil || p.host != "" || p.ctx.Err() != nil || !endedBadly(p) {
		return false
	}
	p.resumeMu.Lock()
	defer p.resumeMu.Unlock()
	w, ok := findWindowState(sess.GetState(), p.windowID)
	if !ok || w.PTYID != p.ID {
		return false
	}
	led := p.keepOpen != nil && p.keepOpen.direct != nil && p.keepOpen.direct.Led
	if p.ExitSignal() == 0 && !led {
		return false
	}
	if !led && w.AgentSessionID == "" {
		return false
	}
	code, _ := p.ExitStatus()
	d.agentEnded(sess, w, d.whyAgentEnded(code, p.ExitSignal()), led && tell)
	return led || w.AgentSessionID != ""
}

func (d *Daemon) agentEnded(sess *Session, w WindowState, why string, tellLead bool) {
	if !d.agentsEnabled() {
		return
	}
	o, resumable := d.recordedOffer(sess.Name(), w)
	if resumable && d.resumeAgents != resumeModeOff {
		it := d.resumeItem(o)
		it.Ended, it.Batch = why, d.ends.batchOf(w.ID, time.Now())
		d.attention.openResume(it)
	}
	LogBasic("Agent %s ended without a request: %s", shortWindowID(w.ID), why)
	if !tellLead || w.StartedBy == nil || d.ends.starts(w.ID) {
		return
	}
	lead := *w.StartedBy
	d.ends.add(lead, agentEnd{
		session: sess.Name(), window: w.ID, name: windowNameOrID(w), why: why,
		resume: resumable, risky: o.risky, left: o.left,
	}, time.Now(), func() { d.tellAgentsEnded(lead) })
}

func (d *Daemon) flushAgentEnds() {
	for _, lead := range d.ends.waiting() {
		d.tellAgentsEnded(lead)
	}
}

func (d *Daemon) tellAgentsEnded(lead PaneRef) {
	d.ends.sending.Lock()
	defer d.ends.sending.Unlock()
	ends := d.ends.take(lead)
	if len(ends) == 0 || d.ctx.Err() != nil {
		return
	}
	subject := "Your agent " + ends[0].name + " ended"
	child := WindowState{ID: ends[0].window, CustomName: ends[0].name}
	if len(ends) > 1 {
		subject = strconv.Itoa(len(ends)) + " of your agents ended"
	}
	mem, _ := readMemory()
	if d.mailParent(lead, "", d.sessionHoldingWindow(ends[0].window), child, subject, agentsEndedWords(ends, mem), "", "") != 0 {
		d.hurryMailWake(lead.Window)
	}
}

func agentsEndedWords(ends []agentEnd, mem memoryRead) string {
	lines := make([]string, 0, len(ends)+3)
	resumable, unrecorded := 0, 0
	for _, e := range ends {
		line := "- " + QuotedAgentName(e.name, 40) + ": " + e.why + "."
		if !e.resume {
			unrecorded++
			lines = append(lines, line+" It has no conversation to resume.")
			continue
		}
		resumable++
		line += " Resume it with: tuios resume-agent " + "-s " + shquote.Word(e.session) + " -w " + e.window
		if len(e.left) > 0 {
			line += "\n  Only the person can resume this one. tuios omits " + strings.Join(e.left, ", ") + "."
		}
		lines = append(lines, line)
	}
	head := "This agent ended. Nobody asked it to."
	if len(ends) > 1 {
		head = "These agents ended. Nobody asked them to."
	}
	out := "[tuios: " + head + "\n" + strings.Join(lines, "\n")
	if resumable > 0 {
		out += "\nA resume continues the conversation with the saved options."
	}
	if resumable > 1 {
		out += " tuios resumes one agent after another, so you can run the commands together."
	}
	if mem.low() {
		out += "\n" + mem.words() + " A resume waits until memory is free. Do not start more agents now."
	}
	return out + "]"
}

func (d *Daemon) noteShellAgentEnd(sess *Session, ev SessionEvent) {
	if ev.ExitCode == nil || *ev.ExitCode <= 0 || *ev.ExitCode == exitInterrupted {
		return
	}
	w, ok := findWindowState(sess.GetState(), ev.Window)
	if !ok || w.AgentLaunch == nil || !w.AgentLaunch.Led || w.AgentSessionID == "" || !agentWasLive(w) {
		return
	}
	code := *ev.ExitCode
	go func() {
		pty := sess.GetPTY(w.PTYID)
		if pty == nil || !shellHoldsForeground(pty, w) {
			return
		}
		d.agentEnded(sess, w, d.whyAgentEnded(code, 0), true)
	}()
}

type oomWatch struct {
	mu      sync.Mutex
	before  uint64
	known   bool
	pressed time.Time
	read    func() (uint64, bool)
}

const (
	oomEpisode = 30 * time.Second
	oomRecent  = time.Minute
)

func (o *oomWatch) kills() (uint64, bool) {
	if o.read != nil {
		return o.read()
	}
	return readOOMKills()
}

func (o *oomWatch) pressure(now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.pressed.IsZero() || now.Sub(o.pressed) > oomEpisode {
		o.before, o.known = o.kills()
	}
	o.pressed = now
}

func (o *oomWatch) tookOne(now time.Time) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.known || now.Sub(o.pressed) > oomRecent {
		return false
	}
	n, ok := o.kills()
	return ok && n > o.before
}

type resumeJob struct {
	session, window string
	argv            []string
	offered         bool
}

type resumeQueue struct {
	mu      sync.Mutex
	jobs    []resumeJob
	running bool
}

const (
	resumeWaitsMemory = "memory"
	resumeWaitsTurn   = "turn"

	resumeSettle     = 3 * time.Second
	resumeSettlePoll = 100 * time.Millisecond
	resumeMemoryPoll = 2 * time.Second
)

func (d *Daemon) queueResume(job resumeJob) string {
	q := &d.resumes
	q.mu.Lock()
	defer q.mu.Unlock()
	low := false
	if mem, ok := readMemory(); ok {
		low = mem.low()
	}
	if !q.running && !low {
		return ""
	}
	waits := resumeWaitsTurn
	if low {
		waits = resumeWaitsMemory
	}
	at := slices.IndexFunc(q.jobs, func(j resumeJob) bool { return j.window == job.window })
	if at < 0 {
		job.offered = d.attention.setResumeWait(job.session, job.window, waits)
		q.jobs = append(q.jobs, job)
	} else {
		q.jobs[at].argv = job.argv
	}
	if !q.running {
		q.running = true
		d.goTracked(func() { d.runResumes("", "") })
	}
	return waits
}

func (d *Daemon) resumeStarted(session, window string) {
	q := &d.resumes
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.running {
		return
	}
	q.running = true
	d.goTracked(func() { d.runResumes(session, window) })
}

func (q *resumeQueue) next() (resumeJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) == 0 {
		q.running = false
		return resumeJob{}, false
	}
	return q.jobs[0], true
}

func (q *resumeQueue) drop(window string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = sortx.DeleteFunc(q.jobs, func(j resumeJob) bool { return j.window == window })
}

func (d *Daemon) runResumes(session, window string) {
	for {
		if window != "" {
			d.waitResumed(session, window)
			window = ""
		}
		job, ok := d.resumes.next()
		if !ok {
			return
		}
		if job.offered && !d.attention.resumeOpen(job.session, job.window) {
			d.resumes.drop(job.window)
			continue
		}
		if mem, ok := readMemory(); ok && mem.low() {
			d.attention.setResumeWait(job.session, job.window, resumeWaitsMemory)
			if !d.pauseResumes(resumeMemoryPoll) {
				return
			}
			continue
		}
		d.resumes.drop(job.window)
		if err := d.runResume(job); err != nil {
			LogError("The resume of %s did not run: %v", shortID(job.window), err)
			d.attention.setResumeWait(job.session, job.window, "")
			continue
		}
		session, window = job.session, job.window
	}
}

func (d *Daemon) pauseResumes(wait time.Duration) bool {
	select {
	case <-d.ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

func (d *Daemon) runResume(job resumeJob) error {
	sess, _ := d.manager.ResolveSession(job.session)
	if sess == nil {
		return errResumeGone
	}
	_, err := d.typeResumeAs(sess, job.window, job.argv)
	return err
}

func (d *Daemon) waitResumed(session, window string) {
	for deadline := time.Now().Add(resumeSettle); time.Now().Before(deadline); {
		sess, _ := d.manager.ResolveSession(session)
		if sess == nil {
			return
		}
		w, ok := findWindowState(sess.GetState(), window)
		if !ok || w.AgentState != AgentStateNone || !d.pauseResumes(resumeSettlePoll) {
			return
		}
	}
}

func (a *attentionStore) setResumeWait(sessionName, window, waits string) bool {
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
	if it.WaitsFor == waits {
		return true
	}
	a.rev++
	it.WaitsFor, it.Seq = waits, a.rev
	a.publish(attentionEvent(AttentionUpdated, *it))
	a.changedLocked()
	return true
}

func (a *attentionStore) resumeOpen(sessionName, window string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.byKey[attentionKey(AttentionResume, sessionName, window, 0)]
	return ok
}

func (d *Daemon) agentMayResume(cs *connState, plan resumePlan, env []string) *verbError {
	if pa := d.paneAuthority(cs); pa == nil || !pa.inPane() || plan.program != nil {
		return nil
	}
	if _, ok := d.callerAgent(cs); !ok {
		return nil
	}
	if len(plan.left) > 0 {
		return resumeForPerson("tuios omits " + strings.Join(plan.left, ", "))
	}
	argv, verr := d.clampChildMode(cs, "resume-agent", plan.harness, plan.argv, env, false)
	if verr != nil {
		return verr
	}
	if !slices.Equal(argv, plan.argv) {
		return resumeForPerson("the agent starts in a wider permission mode than yours")
	}
	return nil
}

func resumeForPerson(why string) *verbError {
	return hintedVerbError(ErrVerbForbidden, "resume-agent is refused: "+why, &VerbHint{
		Detail: "Nothing was started. The person can resume the agent from the Inbox. Ask with tuios ask-human if the work needs it.",
	})
}

func (d *Daemon) memoryRefusal(cs *connState, verb string, anyway bool) *verbError {
	if anyway {
		return nil
	}
	mem, ok := readMemory()
	if !ok || !mem.low() {
		return nil
	}
	if _, agent := d.callerAgent(cs); !agent {
		return nil
	}
	if verb == "start-agent" {
		labels, _ := d.memoryPanes()
		top := memoryPaneSummary(d.readUsage(), labels)
		return hintedVerbError(ErrVerbNotReady, mem.words()+" "+top+" The agent did not start.", &VerbHint{
			Param:  "force",
			Detail: "Wait until memory is free. To start the agent now, pass --force or --low-memory.",
		})
	}
	return hintedVerbError(ErrVerbNotReady, mem.words()+" "+cmp.Or(verb, "start-agent")+" did not start an agent", &VerbHint{
		Param:  "low_memory",
		Detail: "One more agent can make the system kill the agents that run. Wait until memory is free. To start the agent now, pass --low-memory.",
	})
}
