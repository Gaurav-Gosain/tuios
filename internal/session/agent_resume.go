package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	resumeModeAsk  = "ask"
	resumeModeAuto = "auto"
	resumeModeOff  = "off"
)

func resolveResumeMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case resumeModeAuto:
		return resumeModeAuto
	case resumeModeOff:
		return resumeModeOff
	}
	return resumeModeAsk
}

const resumeAutoStagger = 100 * time.Millisecond

const (
	resumeShellWait  = 10 * time.Second
	resumeShellQuiet = 300 * time.Millisecond
	resumePromptPoll = 25 * time.Millisecond
)

type resumeOffer struct {
	session           string
	window            string
	workspace         int
	name              string
	harness           string
	sessionID         string
	argv              []string
	risky             []string
	left              []string
	program           *SavedProgram
	batch             string
	activity          string
	lead, machine, as string
}

func (o resumeOffer) what() string {
	if o.program != nil {
		return "the program"
	}
	return o.harness
}

// ResumeWarning is what a resume command that carries flags turning off
// approvals or sandboxing says about them, wherever the command is shown: a
// Resume row, the agents view's card, list-attention and resume-agent. Empty
// for none.
func ResumeWarning(risky []string) string {
	if len(risky) == 0 {
		return ""
	}
	return "Resumes with approvals off (" + strings.Join(risky, ", ") + ")"
}

func resumeHarnessOf(w *WindowState) string {
	if w.AgentSessionHarness != "" {
		return w.AgentSessionHarness
	}
	return w.AgentHarness
}

func resumeFlagsOf(w *WindowState, hid string) []string {
	if w.AgentFlags == nil || w.AgentFlags.Harness != hid || w.AgentFlags.SessionID != w.AgentSessionID {
		return nil
	}
	return w.AgentFlags.Flags
}

func resumeLeftOf(w *WindowState) []string {
	if k := w.AgentFlags; k != nil && k.Harness == resumeHarnessOf(w) && k.SessionID == w.AgentSessionID && resumeLaunchOf(w) == nil {
		return k.Left
	}
	return nil
}

func agentWasLive(w *WindowState) bool {
	return w.AgentHarness != "" || w.AgentState != AgentStateNone
}

func (d *Daemon) resumeOfferFor(sessionName string, w *WindowState) (resumeOffer, bool) {
	if !d.agentsEnabled() || !agentWasLive(w) {
		return resumeOffer{}, false
	}
	return d.recordedOffer(sessionName, w)
}

func (d *Daemon) recordedOffer(sessionName string, w *WindowState) (resumeOffer, bool) {
	if w.AgentSessionID == "" {
		return resumeOffer{}, false
	}
	a, err := d.resumeArgsOf(sessionName, w)
	if err != nil {
		return resumeOffer{}, false
	}
	lead, machine, as := resumeLead(w)
	return resumeOffer{
		activity: w.AgentLastActivity, lead: lead, machine: machine, as: as,
		session:   sessionName,
		window:    w.ID,
		workspace: w.Workspace,
		name:      AgentName(windowLabelOf(w), 40),
		harness:   a.harness,
		sessionID: w.AgentSessionID,
		argv:      a.shown,
		risky:     a.risky,
		left:      a.left,
	}, true
}

type resumeArgs struct {
	harness     string
	argv, shown []string
	risky, left []string
	protocol    string
	agent       []string
}

func (d *Daemon) resumeArgsOf(sessionName string, w *WindowState) (resumeArgs, error) {
	reg := d.agentMatcher.registry
	a := resumeArgs{harness: resumeHarnessOf(w)}
	l := resumeLaunchOf(w)
	if l == nil {
		argv, err := reg.ResumeArgv(a.harness, w.AgentSessionID, resumeFlagsOf(w, a.harness))
		if err != nil {
			return a, err
		}
		a.argv, a.shown = argv, argv
		a.left = optionNames(resumeLeftOf(w), typedOptionsLost(w, argv))
		a.risky = d.riskyResume(a.harness, argv)
		return a, nil
	}
	argv, err := reg.ResumeLaunchArgv(a.harness, w.AgentSessionID, l.Options)
	if err != nil {
		return a, err
	}
	a.argv, a.shown, a.left = argv, argv, l.Left
	a.risky = d.riskyResume(a.harness, argv)
	if l.Protocol != "" {
		a.protocol, a.agent = l.Protocol, l.agentArgv(argv[0])
		run, verr := d.protocolArgv(l.Protocol, a.harness, w.AgentSessionID, a.agent)
		if verr != nil {
			return a, errors.New(verr.Message)
		}
		a.argv, a.shown = run, append([]string{"tuios"}, run[1:]...)
		return a, nil
	}
	if w.ID != "" {
		if l.Markers {
			a.argv = append(slices.Clip(a.argv), replyMarkerFlags[a.harness], replyMarkerGuidance)
		}
		a.argv, _ = d.withFolderTrust(a.harness, a.argv, w.Cwd)
		if d.mailCommands.Load() {
			a.argv = withMailCommands(a.harness, a.argv, sessionName, w.ID)
		}
	}
	return a, nil
}

func typedOptionsLost(w *WindowState, argv []string) []string {
	l := w.AgentLaunch
	if l == nil || !l.Typed || l.Harness != resumeHarnessOf(w) || l.SessionID != w.AgentSessionID {
		return nil
	}
	back := optionNames(argv)
	return sortx.DeleteFunc(optionNames(l.Options, l.Left), func(name string) bool { return slices.Contains(back, name) })
}

func (d *Daemon) confirmTypedLaunch(sess *Session, window string, pid int) {
	w, ok := findWindowStatePtr(sess.GetState(), window)
	if !ok {
		return
	}
	typed := w.AgentLaunch
	if typed == nil || !typed.Typed || pid <= 1 {
		return
	}
	argv := readProcessInfo(pid).argv
	if len(argv) == 0 {
		return
	}
	runs := *typed
	runs.Typed = false
	w.AgentLaunch = &runs
	a, err := d.resumeArgsOf(sess.Name(), w)
	if err != nil || resumeLaunchOf(w) == nil || !slices.Equal(argv[modeArgsAt(argv):], a.argv[1:]) {
		return
	}
	_ = sess.mutateState(func(st *SessionState) error {
		idx, err := findWindowStateIndex(st.Windows, w.ID)
		if err != nil {
			return err
		}
		if st.Windows[idx].AgentLaunch != typed {
			return errResumeChanged
		}
		st.Windows[idx].AgentLaunch = &runs
		return nil
	})
}

func resumeLaunchOf(w *WindowState) *AgentLaunch {
	l := w.AgentLaunch
	if l == nil || l.Typed || l.Harness != resumeHarnessOf(w) || l.SessionID != w.AgentSessionID {
		return nil
	}
	return l
}

func (w *WindowState) setConversation(hid, id string, replaced bool) {
	if replaced || w.AgentSessionID != id || w.AgentSessionHarness != hid {
		w.AgentLastActivity, w.AgentActivityAt = "", 0
	}
	if replaced || w.AgentSessionID != "" && (w.AgentSessionID != id || w.AgentSessionHarness != hid) {
		if l := w.AgentLaunch; l != nil && l.Harness == hid {
			unproven := *l
			unproven.SessionID, unproven.Typed = id, true
			w.AgentLaunch = &unproven
		} else {
			w.AgentLaunch = nil
		}
		if k := w.AgentFlags; k != nil {
			w.AgentFlags = &KeptFlags{Harness: hid, SessionID: id, PID: k.PID, Start: k.Start}
			if k.Harness == hid {
				w.AgentFlags.Left = optionNames(k.Flags, k.Left)
			}
		}
	}
	if l := w.AgentLaunch; l != nil && l.SessionID == "" && l.Harness == hid {
		bound := *l
		bound.SessionID = id
		w.AgentLaunch = &bound
	}
	if k := w.AgentFlags; k != nil && k.SessionID == "" && k.Harness == hid {
		bound := *k
		bound.SessionID = id
		w.AgentFlags = &bound
	}
	w.AgentSessionHarness, w.AgentSessionID = hid, id
}

func (d *Daemon) riskyResume(hid string, argv []string) []string {
	risky := d.agentMatcher.registry.RiskyFlags(hid, argv)
	if p, ok := harness.PermissionOf(hid, argv, nil); ok && len(risky) == 0 && p.Known && p.Named && p.Level == harness.PermissionFull {
		return []string{p.Mode}
	}
	return risky
}

const resumeShownValue = 48

func resumeShownLine(argv []string) string {
	short := make([]string, len(argv))
	for i, a := range argv {
		if len(a) > resumeShownValue {
			a = cutUTF8(a, resumeShownValue) + "…"
		}
		short[i] = a
	}
	return ProgramCommandText(short)
}

func plainResume(argv []string) bool {
	for _, a := range argv {
		if a == "" || a[0] == '=' || strings.ContainsFunc(a, func(r rune) bool { return r > 126 || !isAlnum(byte(r)) && !strings.ContainsRune("_./:=+-", r) }) {
			return false
		}
	}
	return true
}

func (d *Daemon) applyResumeOffers(offers []resumeOffer) {
	batch := "restart-" + strconv.FormatInt(time.Now().UnixMilli(), 36)
	for i := range offers {
		if offers[i].program == nil && len(offers[i].left) == 0 {
			offers[i].batch = batch
		}
	}
	if len(offers) > 0 {
		d.attention.joinResumes(batch)
	}
	switch d.resumeAgents {
	case resumeModeOff:
		return
	case resumeModeAuto:
		for i, o := range offers {
			if len(o.risky) > 0 || len(o.left) > 0 {
				d.openResumeRow(d.resumeItem(o))
				continue
			}
			go d.autoResume(o, time.Duration(i)*resumeAutoStagger)
		}
		return
	}
	for _, o := range offers {
		d.openResumeRow(d.resumeItem(o))
	}
}

func (d *Daemon) resumeItem(o resumeOffer) AttentionItem {
	if o.program != nil {
		return AttentionItem{
			Kind:      AttentionResume,
			Session:   o.session,
			Window:    o.window,
			Workspace: o.workspace,
			Name:      attentionText(o.name, attentionMaxSummary),
			Summary:   attentionText(ProgramCommandText(o.argv), attentionMaxSummary),
		}
	}
	summary := resumeShownLine(o.argv)
	if len(o.left) > 0 {
		summary = "Omitted " + strings.Join(o.left, ", ") + ". " + summary
	}
	return AttentionItem{
		Kind:       AttentionResume,
		Batch:      o.batch,
		Session:    o.session,
		Window:     o.window,
		Workspace:  o.workspace,
		Harness:    o.harness,
		Name:       attentionText(o.name, attentionMaxSummary),
		Summary:    attentionText(summary, attentionMaxSummary),
		RiskyFlags: o.risky,
		LeftOut:    o.left,

		AgentSessionID: o.sessionID,
		LastActivity:   o.activity, LeadRun: o.lead, LeadMachine: o.machine, LeadAs: o.as,
	}
}

func (d *Daemon) autoResume(o resumeOffer, delay time.Duration) {
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-d.ctx.Done():
			return
		}
	}
	sess, _ := d.manager.ResolveSession(o.session)
	if sess == nil {
		return
	}
	if mem, ok := readMemory(); ok && mem.low() {
		LogBasic("Not resuming %s in %s now: %s", o.what(), shortID(o.window), mem.words())
		d.openResumeRow(d.resumeItem(o))
		return
	}
	pty, err := d.resolvePTYForTarget(sess, o.window)
	if err != nil {
		return
	}
	if err = d.typeResumeWhenReady(sess, pty, o.window); err == nil {
		return
	}
	if d.ctx.Err() == nil && !pty.IsExited() {
		if !errors.Is(err, errResumeGone) {
			LogError("Automatic resume of %s in %s failed, asking instead: %v", o.what(), shortID(o.window), err)
		}
		d.openResumeRow(d.resumeItem(o))
	}
}

var errResumeGone = errors.New("the pane closed")

func (d *Daemon) typeResumeWhenReady(sess *Session, pty *PTY, window string) error {
	if plan, err := d.planResume(sess, window); err == nil && d.startsInPlace(pty, &plan) {
		_, err = d.typeResume(sess, window, true)
		return err
	}
	err := errResumeBusy
	deadline := time.Now().Add(resumeShellWait)
	for waitShellPrompt(d.ctx, pty, deadline, resumeShellQuiet) {
		if d.ctx.Err() != nil || pty.IsExited() {
			return errResumeGone
		}
		if _, err = d.typeResume(sess, window, true); err == nil {
			return nil
		}
		if !errors.Is(err, errResumeBusy) || !time.Now().Before(deadline) {
			return err
		}
		select {
		case <-time.After(min(resumePromptPoll, time.Until(deadline))):
		case <-d.ctx.Done():
			return errResumeGone
		}
	}
	if d.ctx.Err() != nil || pty.IsExited() {
		return errResumeGone
	}
	return err
}

func waitShellPrompt(ctx context.Context, pty *PTY, deadline time.Time, quiet time.Duration) bool {
	tick := time.NewTicker(resumePromptPoll)
	defer tick.Stop()
	for {
		if ctx.Err() != nil || pty.IsExited() {
			return false
		}
		if !time.Now().Before(deadline) {
			return false
		}
		if facts := pty.ShellFacts(); facts.PromptReady || !facts.Seen && !pty.expectsMarks && pty.quietFor(quiet) {
			return true
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return false
		}
	}
}

var errResumeNothing = errors.New("no resumable conversation")

var errResumeEnded = errors.New("the program ended")
var errResumeBusy = errors.New("the pane is running a program")

var errResumeRemote = errors.New("the pane is on another machine")

type resumePlan struct {
	window    *WindowState
	harness   string
	sessionID string
	argv      []string
	shown     []string
	risky     []string
	left      []string
	program   *SavedProgram
	protocol  string
	agent     []string
	newPane   bool
}

func (p *resumePlan) command() string {
	if p.program != nil {
		return ProgramCommandText(p.argv)
	}
	if plainResume(p.shown) {
		return harness.ResumeCommandLine(p.shown)
	}
	words := make([]string, len(p.shown))
	for i, a := range p.shown {
		words[i] = shquote.Word(a)
	}
	return strings.Join(words, " ")
}

func (d *Daemon) planResume(sess *Session, target string) (resumePlan, error) {
	state := sess.GetState()
	if target == "" {
		id, err := focusedWindowID(state)
		if err != nil {
			return resumePlan{}, err
		}
		target = id
	}
	idx, err := findWindowStateIndex(state.Windows, target)
	if err != nil {
		return resumePlan{}, err
	}
	row := state.Windows[idx]
	w := &row
	if w.Host != "" {
		return resumePlan{window: w}, errResumeRemote
	}
	if sp := d.programOffers.get(w.ID); sp != nil {
		return resumePlan{window: w, argv: sp.Argv, program: sp}, nil
	}
	if w.AgentSessionID == "" {
		return resumePlan{window: w}, errResumeNothing
	}
	return d.planOf(sess.Name(), w)
}

func (d *Daemon) planOf(sessionName string, w *WindowState) (resumePlan, error) {
	a, err := d.resumeArgsOf(sessionName, w)
	return resumePlan{window: w, harness: a.harness, sessionID: w.AgentSessionID, argv: a.argv, shown: a.shown, risky: a.risky, left: a.left, protocol: a.protocol, agent: a.agent}, err
}

var errResumeChanged = errors.New("the resume command changed while it waited")

func protocolAgentGone(w *WindowState) bool {
	return w.AgentState == AgentStateErrored && w.AgentMessage == agentproto.AgentExited
}

func shellHoldsForeground(pty *PTY, w *WindowState) bool {
	pid := pty.ShellPID()
	if pid <= 0 || pty.IsExited() {
		return false
	}
	if pgid, ok := freshForegroundPGID(pid); ok {
		return pgid == pid && (foregroundIsGroup || loginShells[agentBaseName(readProcessInfo(pid).comm)])
	}
	return w.ForegroundCmd == "" && w.AgentState == AgentStateNone
}

func (d *Daemon) typeResume(sess *Session, target string, newShell bool) (resumePlan, error) {
	return d.typeResumeAs(sess, target, nil, newShell)
}

func (d *Daemon) typeResumeAs(sess *Session, target string, want []string, newShell bool) (resumePlan, error) {
	plan, err := d.planResume(sess, target)
	if err != nil {
		return plan, err
	}
	if want != nil && !slices.Equal(want, plan.argv) {
		return plan, errResumeChanged
	}
	pty, err := d.resolvePTYForTarget(sess, plan.window.ID)
	if err != nil {
		return plan, err
	}
	if pty.IsExited() {
		if plan.program != nil {
			return plan, errResumeEnded
		}
		if err := d.restartAgent(sess, pty, &plan); err != nil {
			return plan, errors.Join(errResumeEnded, err)
		}
		return plan, nil
	}
	if pty.keepOpen != nil && pty.keepOpen.direct != nil {
		return plan, errResumeBusy
	}
	if d.paneProtocol(plan.window.ID) != "" {
		if plan.protocol == "" || !protocolAgentGone(plan.window) {
			return plan, errResumeBusy
		}
		return plan, d.restartAgent(sess, pty, &plan)
	}
	if d.startsInPlace(pty, &plan) {
		if err := d.restartAgent(sess, pty, &plan); newShell || !errors.Is(err, errResumeTouched) {
			return plan, err
		}
	}
	if !shellHoldsForeground(pty, plan.window) {
		return plan, errResumeBusy
	}
	if !d.takesResumeLine(pty, &plan) {
		if newShell {
			return plan, errResumeTouched
		}
		return d.resumeInNewPane(sess, &plan)
	}
	use := inputResume
	if newShell || d.attention.resumeOpen(sess.Name(), plan.window.ID) {
		use = inputResumeEnded
	}
	if why, _ := d.agentInput(sess, plan.window.ID, use); why != "" {
		return plan, inputHeld(why)
	}
	if plan.program != nil {
		typed, err := d.typeProgramResume(sess, pty, &plan)
		if err != nil {
			return plan, err
		}
		if !typed {
			return d.resumeInNewPane(sess, &plan)
		}
		d.attention.closeResume(sess.Name(), plan.window.ID, AttentionClosedResolved)
		return plan, nil
	}
	line, remove := harness.ResumeCommandLine(plan.argv), func() {}
	if !plainResume(plan.argv) {
		if line, remove, err = d.programResumeLine(sess, &SavedProgram{Argv: plan.argv}); err != nil {
			return plan, err
		}
	}
	ran := pty.ShellFacts().CommandSeq
	typed, err := pty.writeAtPrompt(line)
	if err != nil || !typed {
		remove()
		if err == nil {
			return d.resumeInNewPane(sess, &plan)
		}
		return plan, err
	}
	sess.setStartIdle(plan.window, false)
	sess.noteLaunchTyped(plan.window)
	d.attention.closeResume(sess.Name(), plan.window.ID, AttentionClosedResolved)
	d.goTracked(func() { d.watchTypedResume(sess, pty, plan.window, ran) })
	return plan, nil
}

func (s *Session) setStartIdle(window *WindowState, idle bool) {
	if window.AgentStart == nil {
		return
	}
	_ = s.mutateState(func(st *SessionState) error {
		idx, err := findWindowStateIndex(st.Windows, window.ID)
		if err != nil || st.Windows[idx].PTYID != window.PTYID {
			return errResumeChanged
		}
		st.Windows[idx].AgentStart = st.Windows[idx].AgentStart.idle(idle)
		return nil
	})
}

func (s *Session) noteLaunchTyped(window *WindowState) {
	_ = s.mutateState(func(st *SessionState) error {
		idx, err := findWindowStateIndex(st.Windows, window.ID)
		if err != nil {
			return err
		}
		w := &st.Windows[idx]
		if w.AgentSessionID != window.AgentSessionID || w.AgentLaunch != window.AgentLaunch {
			return errResumeChanged
		}
		w.AgentFlags = nil
		w.AgentLastActivity, w.AgentActivityAt = "", 0
		if l := w.AgentLaunch; l != nil {
			typed := *l
			typed.Typed = true
			w.AgentLaunch = &typed
		}
		return nil
	})
}

func (d *Daemon) verbResumeAgent(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session      string `json:"session"`
		Window       string `json:"window"`
		DryRun       bool   `json:"dry_run"`
		Conversation string `json:"conversation"`
		Harness      string `json:"harness"`
		Workspace    int    `json:"workspace"`
		All          bool   `json:"all"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.All {
		if p.Window != "" || p.Conversation != "" {
			return nil, invalidParam("all", "give all, or one window or conversation")
		}
		if p.Session == "" {
			return d.resumeAll(cs, "", p.DryRun)
		}
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	if p.All {
		return d.resumeAll(cs, sess.Name(), p.DryRun)
	}
	var plan resumePlan
	var err error
	waits := ""
	if p.Conversation != "" {
		if p.Window != "" {
			return nil, invalidParam("window", "give window or conversation, not both")
		}
		plan, verr = d.resumeConversation(cs, sess, p.Harness, p.Conversation, p.Workspace, p.DryRun)
		if verr != nil {
			return nil, verr
		}
	} else if p.DryRun {
		plan, err = d.planResume(sess, p.Window)
	} else {
		plan, waits, err = d.resumeNow(cs, sess, p.Window)
	}
	if err != nil {
		return nil, d.resumeError(sess, &plan, err)
	}
	winID := ""
	if plan.window != nil {
		winID = plan.window.ID
	}
	out := map[string]any{
		"type":             "agent_resumed",
		"window_id":        winID,
		"harness":          plan.harness,
		"agent_session_id": plan.sessionID,
		"argv":             plan.argv,
		"command":          plan.command(),
		"risky_flags":      plan.risky,
		"warning":          ResumeWarning(plan.risky),
		"typed":            !p.DryRun && waits == "",
	}
	if len(plan.left) > 0 {
		out["left_out"] = plan.left
	}
	if plan.newPane {
		out["new_pane"] = true
	}
	if waits != "" {
		out["waits_for"] = waits
		if mem, ok := readMemory(); ok && waits == resumeWaitsMemory {
			out["memory"] = mem.words()
		}
	}
	return out, nil
}

func (d *Daemon) resumeNow(cs *connState, sess *Session, target string) (resumePlan, string, error) {
	plan, err := d.planResume(sess, target)
	if err != nil {
		return plan, "", err
	}
	if plan.program != nil {
		plan, err = d.typeResume(sess, target, false)
		return plan, "", err
	}
	pty, err := d.resolvePTYForTarget(sess, plan.window.ID)
	if err != nil {
		return plan, "", err
	}
	direct := pty.keepOpen != nil && pty.keepOpen.direct != nil
	if verr := d.agentMayResume(cs, &plan, directEnv(pty)); verr != nil {
		return plan, "", verr
	}
	switch {
	case pty.IsExited():
	case d.paneProtocol(plan.window.ID) != "":
		if plan.protocol == "" || !protocolAgentGone(plan.window) {
			return plan, "", errResumeBusy
		}
	case direct || !d.startsInPlace(pty, &plan) && !shellHoldsForeground(pty, plan.window):
		return plan, "", errResumeBusy
	}
	job := resumeJob{session: sess.Name(), window: plan.window.ID, argv: plan.argv}
	if waits := d.queueResume(job); waits != "" {
		return plan, waits, nil
	}
	if plan, err = d.typeResumeAs(sess, plan.window.ID, plan.argv, false); err == nil {
		d.resumeStarted(sess.Name(), plan.window.ID)
	}
	return plan, "", err
}

func (d *Daemon) resumeConversation(cs *connState, sess *Session, harnessID, id string, ws int, dryRun bool) (resumePlan, *verbError) {
	c, ok := d.conversations.find(harnessID, id)
	if !ok {
		return resumePlan{}, hintedVerbError(ErrVerbNotResumable, "no ended conversation has id "+echoName(id), &VerbHint{
			Verb: "list-conversations", Command: "tuios call list-conversations",
		})
	}
	ended := &WindowState{AgentSessionID: c.ID, AgentSessionHarness: c.Harness, AgentLaunch: c.Launch}
	if c.Launch == nil {
		ended.AgentFlags = &KeptFlags{Harness: c.Harness, SessionID: c.ID, Flags: c.Flags, Left: c.Left}
	}
	plan, err := d.planOf(sess.Name(), ended)
	if err != nil {
		return plan, d.resumeError(sess, &plan, err)
	}
	if verr := d.agentMayResume(cs, &plan, nil); verr != nil {
		return plan, verr
	}
	if dryRun {
		return plan, nil
	}
	admit, _ := jsonx.Marshal(map[string]any{"session": sess.Name(), "cwd": c.Cwd})
	if _, _, verr := d.admitVerb(cs, "new-window", admit); verr != nil {
		return plan, verr
	}
	if ws <= 0 {
		ws = d.callerWorkspaceIn(cs, sess)
	}
	if _, statErr := os.Stat(c.Cwd); statErr != nil {
		c.Cwd = ""
	}
	win, verr, err := d.addWindowFor(cs, "resume-agent", sess, NewWindowOptions{Cwd: c.Cwd, Workspace: ws, Focus: true, startsAgent: true},
		func(ptyID string) { d.notifyPTYClosed(sess.ID, ptyID) })
	if verr != nil {
		return plan, verr
	}
	if err != nil {
		return plan, newWindowErr(err, sess, ws)
	}
	_ = sess.mutateState(func(st *SessionState) error {
		idx, err := findWindowStateIndex(st.Windows, win.ID)
		if err != nil {
			return err
		}
		w := &st.Windows[idx]
		w.AgentSessionID, w.AgentSessionHarness = c.ID, c.Harness
		w.AgentFlags = ended.AgentFlags
		if l := resumeLaunchOf(ended); l != nil {
			own := *l
			own.Led = false
			w.AgentLaunch = &own
		}
		return nil
	})
	if win.Unplaced && d.findTUIClient(sess.ID) != nil {
		d.awaitPlacement(sess, win.ID, win.PTYID, newWindowPlaceWait)
	}
	plan.window = &win
	pty := sess.GetPTY(win.PTYID)
	if pty == nil {
		return plan, newVerbError(ErrVerbPTYNotFound, "the new window closed")
	}
	if err := d.typeResumeWhenReady(sess, pty, win.ID); err != nil {
		return plan, d.resumeError(sess, &plan, err)
	}
	return plan, nil
}

func (d *Daemon) resumeError(sess *Session, plan *resumePlan, err error) *verbError {
	switch {
	case errors.Is(err, errResumeChanged):
		return hintedVerbError(ErrVerbNotReady, "the pane changed while the resume waited, so nothing was typed", &VerbHint{
			Command: "tuios resume-agent " + paneArgs(sess, plan.window.ID),
		})
	case errors.Is(err, errResumeTouched):
		return hintedVerbError(ErrVerbNotReady, "the prompt of the pane can hold text, so nothing was typed", &VerbHint{
			Command: "tuios resume-agent " + paneArgs(sess, plan.window.ID),
			Detail:  "The agent then starts in a new pane.",
		})
	case errors.Is(err, errResumeEnded):
		return hintedVerbError(ErrVerbNotReady, "The program ended. Run the resume command in a new pane.", &VerbHint{
			Command: plan.command(),
		})
	case errors.Is(err, errResumeBusy):
		return verbErrCmdVerb(ErrVerbNotReady, "the pane is running a program, so nothing was typed", "tuios capture-pane "+paneArgs(sess, plan.window.ID), "capture-pane", "resume-agent types only into a pane whose shell is at its prompt, so the command cannot land in an editor or another agent. Quit what runs there, or open a new pane, and try again.")
	case errors.Is(err, errResumeRemote):
		return verbErrDetail(ErrVerbNotResumable, "the pane runs on "+echoName(plan.window.Host)+", resume it there", "The conversation belongs to the machine the pane runs on.")
	case errors.Is(err, errResumeNothing):
		return hintedVerbError(ErrVerbNotResumable, "no conversation is recorded for this pane", d.noConversationHint(plan.window))
	case errors.Is(err, harness.ErrNoResume):
		return verbErrCmd(ErrVerbNotResumable, "harness "+echoName(plan.harness)+" has no resume command", "tuios explain-agent-detect", "A harness manifest names its resume command in a [resume] block. Add one in a manifest under the user harness directory to resume this harness.")
	case errors.Is(err, harness.ErrBadResumeID):
		return verbErrDetail(ErrVerbNotResumable, "the recorded conversation id cannot be typed safely", "A resume command takes an id of letters, digits and _ . / : - only, which every shell reads as one argument. This id is not one, so it is never typed.")
	}
	return mapResolveErr(err, sess)
}

func (d *Daemon) noConversationHint(w *WindowState) *VerbHint {
	hid := resumeHarnessOf(w)
	if hid == "" && w.AgentLaunch != nil {
		hid = w.AgentLaunch.Harness
	}
	launched := w.AgentLaunch != nil && w.AgentLaunch.Protocol != ""
	switch {
	case launched || d.paneProtocol(w.ID) == agentproto.ProtocolCodex:
		return &VerbHint{
			Command: "tuios call list-conversations",
			Detail:  "This pane runs Codex over its app-server. tuios records the conversation at the first prompt. A pane that an older tuios started has no record. Start a new agent there.",
		}
	case d.paneProtocol(w.ID) != "":
		return &VerbHint{Detail: "This pane runs its agent over ACP. tuios does not resume such an agent. Start a new one."}
	}
	hint := &VerbHint{
		Verb:    "set-agent-session",
		Command: "tuios integration status",
		Detail:  "A pane has a conversation to resume after the hook of its agent reports one (agent_session_id). tuios integration install sets up the hook.",
	}
	if t, ok := integration.LookupTarget(hid); ok {
		hint.Command = "tuios integration install " + t.ID
	}
	return hint
}

type directAgent struct {
	Program string
	Env     []string
	Led     bool
	Resumed time.Time
	NoStart bool
	flags   *KeptFlags
	launch  *AgentLaunch
}

func (d *Daemon) restartAgent(sess *Session, old *PTY, plan *resumePlan) error {
	release, ok := d.pipes.tryHold("An agent is starting")
	if !ok {
		return errResumeGone
	}
	defer release()
	old.resumeMu.Lock()
	defer old.resumeMu.Unlock()
	w, ok := findWindowStatePtr(sess.GetState(), plan.window.ID)
	if !ok || w.PTYID != old.ID || w.AgentSessionID != plan.sessionID {
		return errResumeGone
	}
	argv := append([]string(nil), plan.argv...)
	shell := !old.IsExited() && d.paneProtocol(w.ID) == ""
	direct := resumedDirect(argv[0], w)
	if plan.protocol != "" {
		direct = nil
	} else if note := old.keepOpen; note != nil && note.direct != nil {
		again := *note.direct
		direct = &again
		direct.Resumed, direct.NoStart = time.Now(), false
		if filepath.Base(direct.Program) == argv[0] {
			argv[0] = direct.Program
		}
	}
	cols, rows := old.Size()
	added := make(chan struct{})
	defer close(added)
	spawn := ptySpawn{
		windowID: w.ID, workspace: w.Workspace, cwd: firstNonEmpty(w.Cwd, sess.windowStartDir(w.ID)),
		command: argv, direct: direct, bear: d.bearAgain(sess, *w), noStartDir: true,
		onExit: func(id string) { <-added; d.notifyPTYClosed(sess.ID, id) },
	}
	if direct != nil {
		spawn.env = direct.Env
	} else {
		d.markProtocolPane(w.ID, plan.protocol)
		paneID := w.ID
		exit := spawn.onExit
		spawn.onExit = func(id string) {
			<-added
			d.protocolPTYExited(sess, paneID, id)
			exit(id)
		}
	}
	fresh, err := sess.createPTY(cols, rows, spawn)
	if err != nil {
		if direct == nil {
			d.unmarkProtocolPane(w.ID)
		}
		return err
	}
	err = sess.mutateState(func(st *SessionState) error {
		if touched, _, _ := old.line.read(); shell && touched {
			return errResumeTouched
		}
		for i := range st.Windows {
			pane := &st.Windows[i]
			if pane.ID != w.ID || pane.PTYID != old.ID {
				continue
			}
			clearLiveAgent(pane)
			pane.AgentFlags, pane.AgentStart = nil, pane.AgentStart.idle(false)
			delete(sess.agentHarnessPIDs, w.ID)
			pane.PTYID = fresh.ID
			pane.ShellPID = fresh.ShellPID()
			return nil
		}
		return errResumeGone
	})
	if err != nil {
		if direct == nil {
			d.unmarkProtocolPane(w.ID)
		}
		_ = sess.ClosePTY(fresh.ID)
		return err
	}
	_ = sess.ClosePTY(old.ID)
	d.attention.closeResume(sess.Name(), w.ID, AttentionClosedResolved)
	d.noteAgentStarted(sess, w.ID)
	return nil
}
