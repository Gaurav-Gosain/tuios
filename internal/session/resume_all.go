package session

import (
	"cmp"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	resumeScopeAll      = "all"
	resumeScopeSession  = "session"
	resumeScopeChildren = "children"
)

type resumedAgent struct {
	Session        string   `json:"session"`
	WindowID       string   `json:"window_id"`
	Name           string   `json:"name"`
	Harness        string   `json:"harness"`
	AgentSessionID string   `json:"agent_session_id"`
	Command        string   `json:"command,omitempty"`
	Warning        string   `json:"warning,omitempty"`
	LeftOut        []string `json:"left_out,omitempty"`
	Typed          bool     `json:"typed"`
	WaitsFor       string   `json:"waits_for,omitempty"`
	NewPane        bool     `json:"new_pane,omitempty"`
	Error          string   `json:"error,omitempty"`
}

type offeredAgent struct {
	sess   *Session
	window *WindowState
}

func (o offeredAgent) name() string { return windowNameOrID(*o.window) }

func (d *Daemon) resumeAll(cs *connState, only string, dryRun bool) (any, *verbError) {
	scope, lead := resumeScopeAll, ""
	if only != "" {
		scope = resumeScopeSession
	}
	pa := d.paneAuthority(cs)
	switch {
	case pa != nil && pa.inPane():
		if d.agentAsks(cs, pa.window) {
			scope, lead = resumeScopeChildren, pa.window
		}
	case only == "" && (pa != nil || cs != nil && cs.viaLink):
		return nil, invalidParam("session", "all needs a session from this caller")
	}
	agents := []resumedAgent{}
	waitsMemory := false
	for _, o := range d.resumeCandidates(only, lead) {
		a := d.resumeOne(cs, o, dryRun)
		waitsMemory = waitsMemory || a.WaitsFor == resumeWaitsMemory
		agents = append(agents, a)
	}
	out := map[string]any{"type": "agents_resumed", "scope": scope, "agents": agents}
	if waitsMemory {
		if mem, ok := readMemory(); ok {
			out["memory"] = mem.words()
		}
	}
	return out, nil
}

func (d *Daemon) agentAsks(cs *connState, window string) bool {
	if _, ok := d.callerAgent(cs); ok {
		return true
	}
	sess := d.sessionHoldingWindow(window)
	if sess == nil {
		return true
	}
	w, ok := findWindowStatePtr(sess.GetState(), window)
	return !ok || agentWasLive(w)
}

func (d *Daemon) resumeCandidates(only, lead string) []offeredAgent {
	items, _, _ := d.attention.list(attentionQuery{session: only, kinds: map[string]bool{AttentionResume: true}})
	var out []offeredAgent
	for _, it := range items {
		if it.Host != "" || it.AgentSessionID == "" || d.programOffers.get(it.Window) != nil {
			continue
		}
		sess := d.manager.GetSession(it.Session)
		if sess == nil {
			continue
		}
		w, ok := findWindowStatePtr(sess.GetState(), it.Window)
		if !ok || lead != "" && (w.StartedBy == nil || w.StartedBy.Window != lead) {
			continue
		}
		row := *w
		out = append(out, offeredAgent{sess: sess, window: &row})
	}
	sortx.SortStableFunc(out, func(a, b offeredAgent) int {
		return cmp.Or(strings.Compare(a.sess.Name(), b.sess.Name()), strings.Compare(a.name(), b.name()))
	})
	return out
}

func (d *Daemon) resumeOne(cs *connState, o offeredAgent, dryRun bool) resumedAgent {
	var plan resumePlan
	var waits string
	var err error
	if plan, err = d.checkResume(cs, o); err == nil && len(plan.left) > 0 {
		err = newVerbError(ErrVerbNotResumable, "tuios omits "+strings.Join(plan.left, ", ")+". To resume it without that, run tuios resume-agent "+paneArgs(o.sess, o.window.ID))
	}
	if err == nil && !dryRun {
		plan, waits, err = d.resumeNow(cs, o.sess, o.window.ID)
	}
	winID := o.window.ID
	if plan.window != nil && plan.window.ID != "" {
		winID = plan.window.ID
	}
	a := resumedAgent{
		Session: o.sess.Name(), WindowID: winID, NewPane: plan.newPane, Name: o.name(),
		Harness: resumeHarnessOf(o.window), AgentSessionID: o.window.AgentSessionID,
		LeftOut: plan.left, Warning: ResumeWarning(plan.risky),
		WaitsFor: waits, Typed: err == nil && !dryRun && waits == "",
	}
	if len(plan.argv) > 0 {
		a.Command = plan.command()
	}
	if err != nil {
		a.Error = d.resumeError(o.sess, &plan, err).Message
	}
	return a
}

func (d *Daemon) checkResume(cs *connState, o offeredAgent) (resumePlan, error) {
	plan, err := d.planResume(o.sess, o.window.ID)
	if err != nil {
		return plan, err
	}
	pty, err := d.resolvePTYForTarget(o.sess, o.window.ID)
	if err != nil {
		return plan, err
	}
	if verr := d.agentMayResume(cs, &plan, directEnv(pty)); verr != nil {
		return plan, verr
	}
	return plan, nil
}

func directEnv(pty *PTY) []string {
	if pty.keepOpen == nil || pty.keepOpen.direct == nil {
		return nil
	}
	return pty.keepOpen.direct.Env
}
