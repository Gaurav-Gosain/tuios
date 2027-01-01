package session

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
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
	// Markers says that tuios gave the agent its own system prompt for reply
	// markers. The text is not saved.
	Markers bool `json:"markers,omitempty"`
	// Protocol is set for an agent that agent-proto ran and can reopen. The
	// first ServerAt of Options stood before the app-server subcommand.
	Protocol string `json:"protocol,omitempty"`
	ServerAt int    `json:"server_at,omitempty"`
}

func (d *Daemon) launchOf(hid string, argv []string, led bool) *AgentLaunch {
	if hid == "" {
		hid = d.childHarness(argv)
	}
	if len(argv) == 0 || hid == "" || d.agentMatcher.registry == nil {
		return nil
	}
	args, markers := withoutReplyMarkers(hid, argv[modeArgsAt(argv):])
	kept, left, ok := d.agentMatcher.registry.LaunchOptions(hid, args)
	if !ok {
		return nil
	}
	return &AgentLaunch{Harness: hid, Options: kept, Left: left, Led: led, Markers: markers}
}

func (d *Daemon) protocolLaunchOf(protocol, hid string, argv []string, led bool) *AgentLaunch {
	l := d.launchOf(hid, argv, led)
	if l == nil {
		return nil
	}
	at := slices.Index(argv, codexServerCommand)
	if protocol != agentproto.ProtocolCodex || l.Harness != protocol || at < 1 {
		l.Left = optionNames(l.Left, []string{"--protocol"})
		return l
	}
	before, _, _ := d.agentMatcher.registry.LaunchOptions(hid, argv[modeArgsAt(argv):at])
	l.Protocol, l.ServerAt = protocol, len(before)
	return l
}

func (l *AgentLaunch) agentArgv(program string) []string {
	at := min(max(l.ServerAt, 0), len(l.Options))
	return slices.Concat([]string{program}, l.Options[:at], []string{codexServerCommand}, l.Options[at:])
}

type agentEnd struct {
	at                    int64
	session, window, name string
	why                   string
	resume                bool
	risky, left           []string
}

type leadBatch struct {
	lead   newsLead
	ends   []agentEnd
	news   []childNews
	first  time.Time
	urgent bool
	alarm  uint64
	timer  *time.Timer
	due    time.Time
}

type agentEndTable struct {
	sending   sync.Mutex
	mu        sync.Mutex
	starting  map[string]bool
	leads     map[string]*leadBatch
	at        map[string]int64
	reads     []*leadRead
	closers   map[string]string
	limits    map[string]string
	changed   map[string]int64
	reports   map[string]*workerReports
	deferred  []heldFinish
	nextAlarm uint64
	tell      func(lead newsLead, alarm uint64)
	batch     string
	batchAt   time.Time
	closed    bool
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

func (t *agentEndTable) add(lead newsLead, now time.Time, ends []agentEnd, n childNews) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	b := t.batchLocked(lead, now)
	if n.gone == goneLeft && n.at == 0 {
		n.at = now.UnixNano()
	}
	if len(ends) > 0 {
		for _, e := range ends {
			b.addEnd(e)
		}
	} else {
		b.addNews(n)
	}
	if b.timer == nil {
		b.first = now
	}
	gather := newsFinishGather
	if ms := testknob.Millis("news_gather_ms"); ms > 0 {
		gather = ms
	}
	wait, longest := gather, gather
	switch {
	case n.gone == goneLeft && len(b.ends) == 0:
		wait, longest = newsLongest, newsLongest
		if b.timer != nil && b.due.Before(now.Add(wait)) {
			return
		}
	case len(b.ends) > 0:
		wait, longest = agentEndGather, agentEndLongest
	case b.urgent:
		wait, longest = newsGather, newsLongest
	}
	wait = max(min(wait, longest-now.Sub(b.first)), 0)
	t.armLocked(b, wait)
}

func (b *leadBatch) addEnd(e agentEnd) {
	if b.lead.host != "" {
		for i, old := range b.ends {
			if old.window == e.window {
				if old.at <= e.at {
					b.ends[i] = e
				}
				return
			}
		}
	}
	b.ends = append(b.ends, e)
}

func (t *agentEndTable) armLocked(b *leadBatch, wait time.Duration) {
	b.due = time.Now().Add(wait)
	if b.timer != nil && b.timer.Stop() {
		b.timer.Reset(wait)
		return
	}
	t.nextAlarm++
	b.alarm = t.nextAlarm
	alarm, lead := b.alarm, b.lead
	b.timer = time.AfterFunc(wait, func() { t.tell(lead, alarm) })
}

//go:noinline
func (t *agentEndTable) batchLocked(lead newsLead, now time.Time) *leadBatch {
	if t.leads == nil {
		t.leads = make(map[string]*leadBatch)
	}
	b := t.leads[lead.key()]
	if b == nil {
		b = &leadBatch{lead: lead, first: now}
		t.leads[lead.key()] = b
	}
	return b
}

func (t *agentEndTable) take(lead string, alarm uint64) (*leadBatch, []*leadRead) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.leads[lead]
	if b == nil || alarm != 0 && b.alarm != alarm {
		return nil, nil
	}
	b.stop()
	delete(t.leads, lead)
	if alarm != 0 {
		t.keepDeparturesLocked(b, time.Now())
		if len(b.news) == 0 && len(b.ends) == 0 {
			return nil, nil
		}
	}
	var reads []*leadRead
	for _, r := range t.reads {
		if r.reader == b.lead.reader() {
			reads = append(reads, r)
		}
	}
	return b, reads
}

func (t *agentEndTable) keepDeparturesLocked(b *leadBatch, now time.Time) {
	ready := b.news[:0]
	for _, n := range b.news {
		wait := newsLongest - now.Sub(time.Unix(0, n.at))
		ended := false
		if n.window != "" && n.gone == goneLeft && wait > 0 {
			for i := range b.ends {
				if b.ends[i].window == n.window {
					ended = true
					break
				}
			}
		}
		if n.window == "" || n.gone != goneLeft || wait <= 0 || ended {
			ready = append(ready, n)
			continue
		}
		pending := t.batchLocked(b.lead, now)
		pending.addNews(n)
		if pending.timer == nil || now.Add(wait).Before(pending.due) {
			t.armLocked(pending, wait)
		}
	}
	b.news = ready
}

func (b *leadBatch) stop() {
	if b.timer != nil {
		b.timer.Stop()
	}
}

func (t *agentEndTable) hold(lead newsLead, n childNews, r *leadRead) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.batchLocked(lead, time.Now())
	b.addNews(n)
	if b.timer != nil && !b.urgent {
		return
	}
	for _, o := range t.reads {
		if o == r {
			return
		}
	}
	t.armLocked(b, 0)
}

func (t *agentEndTable) openRead(r *leadRead) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reads = append(t.reads, r)
}

func (t *agentEndTable) endRead(r *leadRead, now time.Time, told []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	open := t.reads
	t.reads = nil
	for _, o := range open {
		if o != r {
			t.reads = append(t.reads, o)
		}
	}
	for _, window := range told {
		t.stampLocked(r.reader+" "+window, now)
	}
	for _, b := range t.leads {
		if (b.timer == nil || b.urgent) && b.lead.reader() == r.reader {
			t.armLocked(b, 0)
		}
	}
}

func (t *agentEndTable) stampLocked(key string, now time.Time) {
	for k, at := range t.at {
		if now.UnixNano()-at > int64(newsReadKept) {
			delete(t.at, k)
		}
	}
	if t.at == nil {
		t.at = make(map[string]int64)
	}
	t.at[key] = now.UnixNano()
}

func (t *agentEndTable) wasTold(reader, window string, since int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	at, ok := t.at[reader+" "+window]
	return ok && at >= since
}

func (t *agentEndTable) limitTold(lead string, line newsLine) bool {
	if line.limit == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.limits[lead+" "+line.window] == line.limit
}

func (t *agentEndTable) recordLimit(lead, window, limit string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := lead + " " + window
	if limit == "" {
		delete(t.limits, key)
		return
	}
	if t.limits == nil {
		t.limits = make(map[string]string)
	}
	t.limits[key] = limit
}

func (t *agentEndTable) sent(lead string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stampLocked(lead, now)
}

func (t *agentEndTable) forgetLead(window string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	k := newsLead{ref: PaneRef{Window: window}}.key()
	if b := t.leads[k]; b != nil {
		b.stop()
		delete(t.leads, k)
	}
	delete(t.at, k)
	delete(t.reports, window)
	delete(t.changed, window)
	for key := range t.limits {
		if strings.HasPrefix(key, k+" ") || strings.HasSuffix(key, " "+window) {
			delete(t.limits, key)
		}
	}
}

func (t *agentEndTable) dropNews(window string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, b := range t.leads {
		if i := b.newsAt(window); i >= 0 {
			b.news[i].window = ""
		}
	}
}

func (t *agentEndTable) closing(by string, windows []string) func() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closers == nil {
		t.closers = make(map[string]string)
	}
	for _, w := range windows {
		t.closers[w] = by
	}
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		for _, w := range windows {
			delete(t.closers, w)
		}
	}
}

func (t *agentEndTable) closerOf(window string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closers[window]
}

func (t *agentEndTable) waiting() []newsLead {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]newsLead, 0, len(t.leads))
	for _, b := range t.leads {
		out = append(out, b.lead)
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

func (d *Daemon) whyAgentEnded(p *PTY, code, sig int) string {
	n := endSignal(code, sig)
	switch {
	case n == int(syscall.SIGKILL) && time.Since(time.Unix(0, p.limitHit.Load())) < oomRecent:
		return "the system killed it because its pane reached its memory limit"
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
	w, ok := findWindowStatePtr(sess.GetState(), p.windowID)
	if !ok || w.PTYID != p.ID {
		return false
	}
	led := p.keepOpen != nil && p.keepOpen.direct != nil && p.keepOpen.direct.Led
	failed := p.neverStarted()
	if p.ExitSignal() == 0 && !led && !failed && (p.keepOpen == nil || p.keepOpen.direct == nil || resumeLaunchOf(w) == nil) {
		return false
	}
	if !led && w.AgentSessionID == "" {
		return false
	}
	code, _ := p.ExitStatus()
	why := d.whyAgentEnded(p, code, p.ExitSignal())
	if failed && p.ExitSignal() == 0 {
		why = noStartWords(code)
	}
	d.agentEndedAt(sess, w, why, led && tell, p.exitTime())
	return led || w.AgentSessionID != ""
}

func (d *Daemon) agentEnded(sess *Session, w *WindowState, why string, tellLead bool) {
	d.agentEndedAt(sess, w, why, tellLead, 0)
}

func (d *Daemon) agentEndedAt(sess *Session, w *WindowState, why string, tellLead bool, at int64) {
	if !d.agentsEnabled() {
		return
	}
	o, resumable := d.recordedOffer(sess.Name(), w)
	if resumable && d.resumeAgents != resumeModeOff {
		it := d.resumeItem(o)
		it.EndedAt = at
		if strings.HasPrefix(why, "it did not start") || at > 0 && w.AgentActivityAt > at {
			it.LastActivity = ""
		}
		if it.Ended = why; len(o.left) == 0 {
			it.Batch = d.ends.batchOf(w.ID, time.Now())
		}
		d.openResumeRow(it)
	}
	LogBasic("Agent %s ended without a request: %s", shortWindowID(w.ID), why)
	if !tellLead || d.ends.starts(w.ID) {
		return
	}
	e := agentEnd{
		session: sess.Name(), window: w.ID, name: windowNameOrID(*w), why: why, at: time.Now().UnixNano(),
		resume: resumable, risky: o.risky, left: o.left,
	}
	for _, lead := range d.newsLeads(childLinkOf(w)) {
		d.ends.add(lead, time.Now(), []agentEnd{e}, childNews{})
	}
}

func (d *Daemon) flushAgentEnds() {
	for _, lead := range d.ends.waiting() {
		d.tellLead(lead, 0)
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
	w, ok := findWindowStatePtr(sess.GetState(), ev.Window)
	if !ok || w.AgentLaunch == nil || !w.AgentLaunch.Led && resumeLaunchOf(w) == nil || w.AgentSessionID == "" || !agentWasLive(w) {
		return
	}
	code := *ev.ExitCode
	go func() {
		pty := sess.GetPTY(w.PTYID)
		if pty == nil || !shellHoldsForeground(pty, w) {
			return
		}
		cur, ok := findWindowStatePtr(sess.GetState(), ev.Window)
		if !ok || cur.PTYID != w.PTYID || cur.AgentSessionID != w.AgentSessionID || cur.AgentLaunch != w.AgentLaunch || ev.PTYID != "" && ev.PTYID != w.PTYID {
			return
		}
		if ev.CommandSeq != 0 && pty.ShellFacts().CommandSeq != ev.CommandSeq {
			return
		}
		d.agentEndedAt(sess, w, d.whyAgentEnded(pty, code, 0), w.AgentLaunch.Led, ev.commandAt)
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

func (d *Daemon) queueResume(job resumeJob) string { return d.queueResumeAs(job, false) }

func (d *Daemon) queueResumeAs(job resumeJob, always bool) string {
	q := &d.resumes
	q.mu.Lock()
	defer q.mu.Unlock()
	low := false
	if mem, ok := readMemory(); ok {
		low = mem.low()
	}
	if !q.running && !low && !always {
		return ""
	}
	waits := resumeWaitsTurn
	if low {
		waits = resumeWaitsMemory
	}
	at := -1
	for i, j := range q.jobs {
		if j.window == job.window {
			at = i
			break
		}
	}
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
	_, err := d.typeResumeAs(sess, job.window, job.argv, false)
	return err
}

func (d *Daemon) waitResumed(session, window string) {
	for deadline := time.Now().Add(resumeSettle); time.Now().Before(deadline); {
		sess, _ := d.manager.ResolveSession(session)
		if sess == nil {
			return
		}
		w, ok := findWindowStatePtr(sess.GetState(), window)
		if !ok || w.AgentState != AgentStateNone || !d.pauseResumes(resumeSettlePoll) {
			return
		}
	}
}

func (a *attentionStore) setResumeWait(sessionName, window, waits string) bool {
	return a.setResumeItem(sessionName, window, func(it *AttentionItem) bool {
		was := it.WaitsFor
		it.WaitsFor = waits
		return was != waits
	})
}

func (a *attentionStore) resumeOpen(sessionName, window string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.byKey[attentionKey(AttentionResume, sessionName, window, 0)]
	return ok
}

func (d *Daemon) agentMayResume(cs *connState, plan *resumePlan, env []string) *verbError {
	pa := d.paneAuthority(cs)
	if pa == nil || !pa.inPane() || plan.program != nil {
		return nil
	}
	if _, _, ok := d.callerLimit(cs, pa); !ok && !d.callerActsAsAgent(cs) {
		return nil
	}
	if verr := d.depthLimit(d.paneChainDepth(plan.window.ID), "resume-agent"); verr != nil {
		return verr
	}
	if len(plan.left) > 0 {
		return resumeForPerson("tuios omits " + strings.Join(plan.left, ", "))
	}
	started := plan.argv
	if plan.protocol != "" {
		started = plan.agent
	}
	argv, verr := d.clampChildMode(cs, "resume-agent", plan.harness, started, env, plan.protocol != "")
	if verr != nil {
		return verr
	}
	if !slices.Equal(argv, started) {
		return resumeForPerson("the agent starts in a wider permission mode than yours")
	}
	return nil
}

func resumeForPerson(why string) *verbError {
	return verbErrDetail(ErrVerbForbidden, "resume-agent is refused: "+why, "Nothing was started. The person can resume the agent from the Inbox. Ask with tuios ask-human if the work needs it.")
}

func (d *Daemon) memoryRefusal(cs *connState, verb string, anyway bool) *verbError {
	if anyway {
		return nil
	}
	mem, ok := readMemory()
	if !ok || !mem.low() {
		return nil
	}
	if !d.callerIsAgent(cs) {
		return nil
	}
	if verb == "start-agent" {
		labels, _ := d.memoryPanes()
		top := memoryPaneSummary(d.readUsage(), labels)
		return verbErrParam(ErrVerbNotReady, mem.words()+" "+top+" The agent did not start.", "force", "Wait until memory is free. To start the agent now, pass --force or --low-memory.")
	}
	return verbErrParam(ErrVerbNotReady, mem.words()+" "+cmp.Or(verb, "start-agent")+" did not start an agent", "low_memory", "One more agent can make the system kill the agents that run. Wait until memory is free. To start the agent now, pass --low-memory.")
}
