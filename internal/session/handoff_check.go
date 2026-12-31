package session

import (
	"encoding/json"
)

func (h *holdTable) needsThingHolds() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.things.list) > 0
}

func (d *Daemon) verbDaemonUpgradeCheck(cs *connState, params json.RawMessage) (any, *verbError) {
	if verr := decodeParams(params, &struct{}{}); verr != nil {
		return nil, verr
	}
	if cs != nil && cs.viaLink {
		return nil, verbErrDetail(ErrVerbForbidden, "daemon-upgrade-check is refused over a link", "Run tuios daemon upgrade --check on the machine whose daemon it is.")
	}
	sessions := d.manager.AllSessions()
	panes := 0
	for _, sess := range sessions {
		for _, w := range sess.GetState().Windows {
			if w.PTYID != "" {
				panes++
			}
		}
	}
	blocked := []string{}
	for _, r := range handoffRemotes(sessions) {
		if !r.exited {
			blocked = append(blocked, r.label())
		}
	}
	reason := ""
	if err := d.handoffRefusal(); err != nil {
		reason = err.Error()
	}
	exited := exitedRemoteLabels(sessions)
	if exited == nil {
		exited = []string{}
	}
	return map[string]any{
		"type":              "daemon_upgrade_check",
		"needs_thing_holds": d.holds.needsThingHolds(),
		"live":              reason == "",
		"reason":            reason,
		"blocked":           blocked,
		"close_exited":      exited,
		"panes":             panes,
		"from":              d.version,
		"handoff":           HandoffVersion,
	}, nil
}
