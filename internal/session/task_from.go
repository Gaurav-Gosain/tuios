package session

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func (d *Daemon) taskFromOf(cs *connState, by string) *TaskFrom {
	if by == queueByHuman {
		return nil
	}
	o := d.openerOf(cs)
	if o.holds == nil {
		return nil
	}
	return &TaskFrom{Limit: o.limit}
}

func (d *Daemon) presetArgv(agent, mode string) (hid string, argv []string, verr *verbError) {
	hid = d.harnessNamed(agent)
	chosen, verr := d.withChoice(agentLaunch{harness: hid, argv: []string{agent}}, launchChoice{PermissionMode: mode})
	return hid, chosen.argv, verr
}

func (d *Daemon) cardLimits(c autoCard, preset DispatchPreset) (limit *AgentStart, holds *childLimit) {
	note := func(l AgentStart, from string) {
		if holds == nil || l.Level < holds.Level {
			holds = &childLimit{AgentStart: l, from: from}
		}
	}
	if preset.Limit != nil {
		note(*preset.Limit, "the agent that set the board")
	}
	if c.from != nil && c.from.Limit != nil {
		note(*c.from.Limit, "the agent that wrote the card")
	}
	if holds != nil {
		limit = &holds.AgentStart
	}
	if c.harness == "" {
		return limit, holds
	}
	hid, argv, verr := d.presetArgv(preset.Agent, preset.PermissionMode)
	l, ok := permissionLimit(hid, argv, nil)
	if verr != nil {
		l.Mode, l.Level = preset.PermissionMode, harness.PermissionReadOnly
	}
	if ok {
		note(l, "the preset of the board")
	}
	return limit, holds
}

func (d *Daemon) cardMode(c autoCard, agent string, preset DispatchPreset, holds *childLimit) (mode string, args []string, refused string) {
	if c.harness == "" {
		mode = preset.PermissionMode
	}
	if holds == nil {
		return mode, nil, ""
	}
	hid, argv, verr := d.presetArgv(agent, mode)
	if verr != nil {
		return mode, nil, ""
	}
	p, ranked := harness.PermissionOf(hid, argv, nil)
	if !ranked {
		if hid == d.harnessNamed(preset.Agent) || holds.Level == harness.PermissionFull {
			return mode, nil, ""
		}
		return "", nil, noNarrowMode(agent, holds)
	}
	if p.Known && p.Level <= holds.Level {
		return mode, nil, ""
	}
	if p, _ := harness.PermissionOf(hid, []string{agent}, nil); mode != "" && p.Level <= holds.Level {
		return "", nil, ""
	}
	args, _, ok := harness.PermissionArgs(hid, holds.Level)
	if !ok {
		return "", nil, noNarrowMode(agent, holds)
	}
	return "", args, ""
}

func noNarrowMode(agent string, holds *childLimit) string {
	return cutUTF8("tuios cannot start "+agent+" in a permission mode as narrow as "+holds.from+": "+holds.words()+". Add the card for another agent", taskMaxReason)
}

func (d *Daemon) blockCard(c autoCard, reason string) {
	LogBasic("Task dispatch blocked task %s in session %s: %s", c.id, c.sess.Name(), reason)
	row, _, spec, verr := d.changeTask(c.sess, c.id, func(_ *SessionState, tk *TaskState, now int64) (string, *verbError) {
		if tk.Holder != "" || tk.Blocked != nil || !slices.Contains([]string{TaskStageTodo, TaskStagePlan}, tk.Stage) {
			return "", nil
		}
		action, _, verr := c.sess.moveCard(tk, cardMove{kind: moveBlock, by: taskByDispatch, reason: reason}, now)
		return action, verr
	}, func(action string) taskEventSpec {
		if action == "" {
			return taskEventSpec{}
		}
		return taskEventSpec{EventTaskChanged, action, "", reason}
	})
	if verr == nil {
		d.afterTaskSpec(c.sess, spec, row)
	}
}
