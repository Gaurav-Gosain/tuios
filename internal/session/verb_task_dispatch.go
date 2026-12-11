package session

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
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
	pa := d.paneAuthority(cs)
	if pa != nil && pa.grants.Has(GrantAdmin) {
		pa = nil
	}
	var reach []string
	if pa != nil {
		if own := d.sessionHoldingWindow(pa.window); own != nil {
			if proj, _ := projectParam("project", FolderProject(own.windowCwd(pa.window))); proj != "" {
				reach = append(reach, proj)
			}
		}
	}
	if p.Project == "" && p.Window != "" {
		sess, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		p.Project = FolderProject(sess.windowCwd(p.Window))
		if proj, _ := projectParam("project", p.Project); proj != "" {
			reach = append(reach, proj)
		}
	}
	board, _, verr := d.dispatchBoardParam(cs, p, false)
	if verr != nil {
		return nil, verr
	}
	st := d.dispatch.status(board, time.Now())
	if pa != nil {
		if st.Board != nil && st.Board.Project != "" && !slices.Contains(reach, st.Board.Project) {
			return nil, grantForbidden("get-task-dispatch", pa, "no pane in the pane's own session works in project "+echoName(st.Board.Project))
		}
		st.Boards = slices.DeleteFunc(st.Boards, func(row DispatchBoardRow) bool {
			if row.Session != "" {
				return !d.sessionInScope(pa.session, row.Session)
			}
			return !slices.Contains(reach, row.Project)
		})
	}
	d.autoStatus(&st)
	st.Type = "task_dispatch"
	return st, nil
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
		return nil, hintedVerbError(ErrVerbForbidden, "set-task-dispatch "+p.Action+" is refused from a pane: only pause is open to every pane", &VerbHint{
			Command: "tuios task dispatch pause",
			Detail:  "Nothing changed. The person changes a board's mode, quiet hours, and starts dispatch again, from the agents view or a shell outside the panes.",
		})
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
		if p.Quiet != "" && p.Quiet != "off" {
			if _, _, ok := parseQuietHours(p.Quiet); !ok {
				ds.mu.Unlock()
				return nil, invalidParam("quiet", "quiet is a span of local time such as 22:00-07:00, or off")
			}
			ds.f.Quiet = p.Quiet
		} else {
			ds.f.Quiet = ""
		}
	}
	ds.saveLocked()
	ds.mu.Unlock()
	LogBasic("Task dispatch %s by %s", p.Action, caller.by)
	d.publishDispatch(p.Action, reason)
	d.kickAuto()
	go d.offerPull()
	st := ds.status(board, time.Now())
	d.autoStatus(&st)
	st.Type = "task_dispatch"
	return st, nil
}

func taskDispatchVerbs(humanNonce verbParam) map[string]verbEntry {
	status := []verbParam{
		{Name: "paused", Type: "bool"},
		{Name: "paused_by", Type: "string"},
		{Name: "stopped", Type: "string"},
		{Name: "quiet", Type: "string"},
		{Name: "quiet_now", Type: "bool"},
		{Name: "boards", Type: "[]object"},
		{Name: "cap", Type: "int"},
		{Name: "machine_cap", Type: "int"},
		{Name: "running", Type: "int"},
		{Name: "board", Type: "object"},
	}
	board := []verbParam{
		sessionParam,
		{Name: "project", Type: "string"},
	}
	window := verbParam{Name: "window", Type: "string"}
	return map[string]verbEntry{
		"get-task-dispatch": {
			scope:   scopeRead,
			link:    needList,
			params:  append(slices.Clone(board), window),
			returns: status,
			handler: (*Daemon).verbGetTaskDispatch,
		},
		"set-task-dispatch": {
			scope: scopeTask,
			link:  needWrite,
			params: append(slices.Clone(board),
				verbParam{Name: "action", Type: "string", Required: true, Accepted: dispatchActions},
				verbParam{Name: "mode", Type: "string", Accepted: DispatchModes},
				verbParam{Name: "quiet", Type: "string"},
				verbParam{Name: "agent", Type: "string"},
				verbParam{Name: "model", Type: "string"},
				verbParam{Name: "effort", Type: "string"},
				verbParam{Name: "permission_mode", Type: "string"},
				verbParam{Name: "machine", Type: "string"},
				verbParam{Name: "cap", Type: "int"},
				verbParam{Name: "machine_cap", Type: "int"},
				verbParam{Name: "verify", Type: "string"},
				verbParam{Name: "verify_timeout", Type: "int"},
				humanNonce,
			),
			returns: status,
			handler: (*Daemon).verbSetTaskDispatch,
		},
	}
}
