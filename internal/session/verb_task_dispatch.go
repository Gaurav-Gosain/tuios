package session

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

type taskDispatchParams struct {
	Action         string `json:"action"`
	Mode           string `json:"mode"`
	Session        string `json:"session"`
	Project        string `json:"project"`
	Window         string `json:"window"`
	Quiet          string `json:"quiet"`
	HumanNonce     string `json:"human_nonce"`
	Agent          string `json:"agent"`
	Model          string `json:"model"`
	Effort         string `json:"effort"`
	PermissionMode string `json:"permission_mode"`
	Machine        string `json:"machine"`
	Cap            *int   `json:"cap"`
	MachineCap     *int   `json:"machine_cap"`
	Verify         string `json:"verify"`
	VerifyTimeout  int    `json:"verify_timeout"`
}

func (d *Daemon) presetParam(p taskDispatchParams) (*DispatchPreset, *verbError) {
	agent := strings.TrimSpace(p.Agent)
	if agent == "" {
		return nil, nil
	}
	if !harness.LaunchValueOK(agent) {
		return nil, invalidParam("agent", "agent is one harness id or program name, such as claude")
	}
	for _, v := range []string{p.Model, p.Effort, p.PermissionMode} {
		if v != "" && !harness.LaunchValueOK(v) {
			return nil, invalidParam("agent", "model, effort and permission_mode are one word each")
		}
	}
	machine := strings.TrimSpace(p.Machine)
	if machine != "" && machine != TaskMachineAny && machine != dispatchMachineHere && !slices.Contains(d.farHosts(), machine) {
		return nil, invalidParam("machine", "machine is here, any, or a linked machine")
	}
	return &DispatchPreset{Agent: agent, Model: p.Model, Effort: p.Effort, PermissionMode: p.PermissionMode, Machine: machine}, nil
}

func (d *Daemon) dispatchBoardParam(cs *connState, p taskDispatchParams, need bool) (string, *Session, *verbError) {
	project, verr := projectParam("project", p.Project)
	if verr != nil {
		return "", nil, verr
	}
	if project == "" && p.Session == "" && !need {
		return "", nil, nil
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return "", nil, verr
	}
	return dispatchBoardKey(sess.Name(), project), sess, nil
}

func (d *Daemon) verbGetTaskDispatch(cs *connState, params json.RawMessage) (any, *verbError) {
	var p taskDispatchParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	views := d.dispatchViews(cs)
	if p.Project == "" && p.Window != "" {
		sess, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		p.Project = FolderProject(sess.windowCwd(p.Window))
		if proj, _ := projectParam("project", p.Project); proj != "" {
			for i := range views {
				views[i].projects = append(views[i].projects, proj)
			}
		}
	}
	board, _, verr := d.dispatchBoardParam(cs, p, false)
	if verr != nil {
		return nil, verr
	}
	st := d.dispatch.status(board, time.Now())
	for _, v := range views {
		if st.Board != nil && st.Board.Project != "" && !slices.Contains(v.projects, st.Board.Project) {
			return nil, v.deny("no pane in the pane's own session works in project " + echoName(st.Board.Project))
		}
	}
	d.autoStatus(&st)
	d.scopeDispatch(&st, views)
	st.Type = "task_dispatch"
	return st, nil
}

type dispatchView struct {
	session  string
	projects []string
	deny     func(why string) *verbError
}

func (d *Daemon) dispatchViews(cs *connState) []dispatchView {
	var views []dispatchView
	add := func(window, session string, deny func(string) *verbError) {
		v := dispatchView{session: session, deny: deny}
		if own := d.sessionHoldingWindow(window); own != nil {
			if proj, _ := projectParam("project", FolderProject(own.windowCwd(window))); proj != "" {
				v.projects = []string{proj}
			}
		}
		views = append(views, v)
	}
	if pa := d.paneAuthority(cs); pa != nil && !pa.grants.Has(GrantAdmin) {
		add(pa.window, pa.session, func(why string) *verbError { return d.grantForbidden("get-task-dispatch", pa, why) })
	}
	if own := d.heldToSession(cs); own != nil {
		add(own.window, d.sessionNameByID(own.sessionID), func(why string) *verbError { return scopeForbidden("get-task-dispatch", why) })
	}
	return views
}

func (d *Daemon) scopeDispatch(st *DispatchStatus, views []dispatchView) {
	if len(views) == 0 {
		return
	}
	outside := func(row DispatchBoardRow) bool {
		return slices.ContainsFunc(views, func(v dispatchView) bool {
			if row.Session != "" {
				return !d.sessionInScope(v.session, row.Session)
			}
			return !slices.Contains(v.projects, row.Project)
		})
	}
	hide := func(row *DispatchBoardRow) {
		if row.Session == "" {
			row.Verify, row.VerifyTimeout, row.Preset, row.Note = "", 0, nil, ""
		}
	}
	st.Boards = sortx.DeleteFunc(st.Boards, outside)
	for i := range st.Boards {
		hide(&st.Boards[i])
	}
	if st.Board != nil {
		if outside(*st.Board) {
			st.Board = nil
			return
		}
		hide(st.Board)
	}
}

// FolderProject is the project of dir, its origin URL, "" for a folder with
// no origin or a file: one. The board applies it to the focused pane's
// folder: on the client, or here for a client attached from another machine,
// which cannot read the folder itself.
func FolderProject(dir string) string {
	if dir == "" {
		return ""
	}
	url, err := worktree.OriginURL(dir)
	if n := worktree.NormalizeRemote(url); err != nil || n == "" || strings.HasPrefix(n, "file:") {
		return ""
	}
	return url
}

func (d *Daemon) verbSetTaskDispatch(cs *connState, params json.RawMessage) (any, *verbError) {
	var p taskDispatchParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if !slices.Contains(dispatchActions, p.Action) {
		return nil, invalidParam("action", "action is one of mode, pause, resume, quiet, preset, cap or verify", dispatchActions...)
	}
	board, sess, verr := d.dispatchBoardParam(cs, p, p.Action == dispatchActionMode || p.Action == dispatchActionPreset || p.Action == dispatchActionVerify)
	if verr != nil {
		return nil, verr
	}
	if sess == nil {
		if sess, verr = d.resolveVerbSession(cs, p.Session); verr != nil {
			return nil, verr
		}
	}
	caller, verr := d.taskCallerOf(cs, "set-task-dispatch", sess, p.HumanNonce)
	if verr != nil {
		return nil, verr
	}
	if cs != nil && cs.viaLink && caller.by != queueByHuman {
		return nil, newVerbError(ErrVerbForbidden, "set-task-dispatch is refused over the link: each machine's dispatch is set on that machine")
	}
	if p.Action != dispatchActionPause && caller.window != "" && !caller.admin {
		return nil, verbErrCmd(ErrVerbForbidden, "set-task-dispatch "+p.Action+" is refused from a pane: only pause is open to every pane", "tuios task dispatch pause", "Nothing changed. The person changes a board's mode, quiet hours, and starts dispatch again, from the agents view or a shell outside the panes.")
	}
	if d.heldToSession(cs) != nil && p.Action != dispatchActionPause &&
		(p.Project != "" || slices.Contains([]string{dispatchActionResume, dispatchActionQuiet, dispatchActionCap}, p.Action)) {
		return nil, scopeForbidden("set-task-dispatch", "it changes more than the board of the connection's own session")
	}
	if p.Action == dispatchActionVerify && caller.window != "" {
		return nil, newVerbError(ErrVerbForbidden, "set-task-dispatch verify is refused from every pane")
	}
	verify, verr := verifyCommandParam(p.Verify, p.VerifyTimeout)
	if verr != nil {
		return nil, verr
	}
	preset, verr := d.presetParam(p)
	if verr != nil {
		return nil, verr
	}
	if preset != nil {
		o := d.openerOf(cs)
		if verr := d.checkPreset(o, "set-task-dispatch", preset); verr != nil {
			return nil, verr
		}
		if o.holds != nil {
			preset.Limit = o.limit
		}
	}
	if p.Action == dispatchActionPreset && preset == nil {
		return nil, invalidParam("agent", "preset needs agent: the harness auto starts, such as claude")
	}
	for _, v := range []*int{p.Cap, p.MachineCap} {
		if v != nil && (*v < 0 || *v > dispatchCapMax) {
			return nil, invalidParam("cap", "cap and machine_cap are 0 (the default) to 64")
		}
	}
	ds := &d.dispatch
	ds.mu.Lock()
	reason := ""
	switch p.Action {
	case dispatchActionMode:
		if !slices.Contains(DispatchModes, p.Mode) {
			ds.mu.Unlock()
			return nil, invalidParam("mode", "mode is manual, pull or auto", DispatchModes...)
		}
		b := ds.boardLocked(board, true)
		if preset != nil {
			b.Preset = preset
		}
		if p.Mode == DispatchAuto && b.Preset == nil {
			ds.mu.Unlock()
			return nil, invalidParam("agent", "auto needs a preset: name the agent it starts, such as claude")
		}
		b.Mode = p.Mode
		if !b.keep() {
			delete(ds.f.Boards, board)
		}
		reason = board + " is " + p.Mode
	case dispatchActionPause:
		if !ds.f.Paused {
			ds.f.Paused, ds.f.PausedBy, ds.f.PausedAt = true, caller.by, time.Now().UnixNano()
		}
	case dispatchActionResume:
		ds.f.Paused, ds.f.PausedBy, ds.f.PausedAt, ds.f.Stopped = false, "", 0, ""
		for k, b := range ds.f.Boards {
			b.Failures, b.Stopped = 0, ""
			if !b.keep() {
				delete(ds.f.Boards, k)
			}
		}
	case dispatchActionPreset:
		ds.boardLocked(board, true).Preset = preset
		reason = board + " preset " + preset.Agent
	case dispatchActionCap:
		if p.Cap != nil {
			ds.f.Cap = *p.Cap
		}
		if p.MachineCap != nil {
			ds.f.MachineCap = *p.MachineCap
		}
	case dispatchActionVerify:
		b := ds.boardLocked(board, true)
		b.Verify, b.VerifyTimeout = verify, p.VerifyTimeout
		if verify == "" {
			b.VerifyTimeout = 0
		}
		if !b.keep() {
			delete(ds.f.Boards, board)
		}
		reason = board + " verify"
	case dispatchActionQuiet:
		if p.Quiet == "off" {
			p.Quiet = ""
		}
		if p.Quiet != "" {
			if _, _, ok := parseQuietHours(p.Quiet); !ok {
				ds.mu.Unlock()
				return nil, invalidParam("quiet", "quiet is a span of local time such as 22:00-07:00, or off")
			}
		}
		d.setDispatchQuietLocked(p.Quiet)
	}
	ds.saveLocked()
	ds.mu.Unlock()
	LogBasic("Task dispatch %s by %s", p.Action, caller.by)
	d.publishDispatch(p.Action, reason)
	if !ds.file.savedBy(time.Now().Add(saveReplyWait)) {
		return nil, newVerbError(ErrVerbCommandFailed, "The dispatch change is active. TUIOS cannot confirm the save. Check the disk and repeat the change before restarting.")
	}
	d.kickAuto()
	go d.offerPull()
	st := ds.status(board, time.Now())
	d.autoStatus(&st)
	d.scopeDispatch(&st, d.dispatchViews(cs))
	st.Type = "task_dispatch"
	return st, nil
}

func taskDispatchVerbs(humanNonce verbParam) map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "get-task-dispatch", scope: scopeRead, link: needList, handler: (*Daemon).verbGetTaskDispatch},
		{name: "set-task-dispatch", scope: scopeTask, link: needWrite, handler: (*Daemon).verbSetTaskDispatch},
	})
}
