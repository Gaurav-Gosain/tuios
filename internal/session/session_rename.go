package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

// RenamedSessionMessage is the refusal an attach by an old name gets. The
// wording is parsed back by RenamedSessionTarget, so change both together.
func RenamedSessionMessage(old, current string) string {
	return fmt.Sprintf("session '%s' was renamed to '%s'", old, current)
}

var renamedSessionRE = lazyre.New(`session '(.*)' was renamed to '(.*)'`)

// RenamedSessionTarget reads the new name out of an error that carries
// RenamedSessionMessage. ok is false for every other error.
func RenamedSessionTarget(err error) (current string, ok bool) {
	if err == nil {
		return "", false
	}
	m := renamedSessionRE().FindStringSubmatch(err.Error())
	if m == nil {
		return "", false
	}
	return m[2], true
}

func (d *Daemon) verbRenameSession(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session     string `json:"session"`
		Name        string `json:"name"`
		IfSessionID string `json:"if_session_id"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	if verr := sess.isStill(p.IfSessionID); verr != nil {
		return nil, verr
	}
	old := sess.Name()
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return nil, verbErrParam(ErrVerbInvalidParams, "name is required", "name", "Give the session's new name. To set a display label instead, use set-session-name.")
	}
	if name != old && d.manager.GetSession(name) != nil {
		return nil, hintedVerbError(ErrVerbInvalidParams, "session "+name+" already exists", &VerbHint{
			Param:     "name",
			Command:   "tuios ls",
			Available: d.sessionNames(),
			Detail:    "Each session has its own name. Pick a name no other session has.",
		})
	}
	if _, err := d.manager.renameSessionIf(old, name, p.IfSessionID); err != nil {
		if errors.Is(err, errAnotherSession) {
			return nil, anotherSession(old)
		}
		return nil, verbErrParamOnly(ErrVerbInvalidParams, err.Error(), "name")
	}
	if name != old {
		d.renameHolderSessions(old, name)
	}
	return map[string]any{"type": "session_renamed", "session": name, "old_name": old}, nil
}

var renameNotFollowed = map[string]bool{
	"new-session":  true,
	"kill-session": true,
}

func (d *Daemon) followRenamedSession(verb string, params json.RawMessage) json.RawMessage {
	if renameNotFollowed[verb] || len(params) == 0 {
		return params
	}
	var m map[string]json.RawMessage
	if err := jsonx.Unmarshal(params, &m); err != nil {
		return params
	}
	raw, ok := m["session"]
	if !ok {
		return params
	}
	var name string
	if err := jsonx.Unmarshal(raw, &name); err != nil || name == "" {
		return params
	}
	sess, renamed := d.manager.ResolveSession(name)
	if !renamed || sess == nil {
		return params
	}
	switch verb {
	case "send-agent-message", "queue-prompt", "list-queued", "cancel-queued",
		"claim-task", "finish-task", "release-task", "attach-task", "list-attention":
		var host string
		if m["host"] != nil && jsonx.Unmarshal(m["host"], &host) == nil && host != "" && host != localAttentionHost {
			return params
		}
	}
	m["session"], _ = jsonx.Marshal(sess.Name())
	out, err := jsonx.Marshal(m)
	if err != nil {
		return params
	}
	return out
}

func (d *Daemon) followOwnPane(cs *connState, verb string, params json.RawMessage) json.RawMessage {
	if renameNotFollowed[verb] || cs == nil || cs.viaLink || cs.paneOnly || len(params) == 0 {
		return params
	}
	var named struct {
		Session string `json:"session"`
		Window  string `json:"window"`
	}
	if jsonx.Unmarshal(params, &named) != nil || named.Session == "" || named.Window == "" {
		return params
	}
	if s, renamed := d.manager.ResolveSession(named.Session); s != nil && !renamed {
		return params
	}
	holder := d.sessionHoldingWindow(named.Window)
	if holder == nil {
		return params
	}
	if _, placed := d.peerPane(cs).pane(); placed != named.Window {
		return params
	}
	var m map[string]json.RawMessage
	if err := jsonx.Unmarshal(params, &m); err != nil {
		return params
	}
	var session, window string
	if jsonx.Unmarshal(m["session"], &session) != nil || session != named.Session ||
		jsonx.Unmarshal(m["window"], &window) != nil || window != named.Window {
		return params
	}
	m["session"], _ = jsonx.Marshal(holder.Name())
	out, err := jsonx.Marshal(m)
	if err != nil {
		return params
	}
	return out
}

// StaleDaemonError suggests checking the daemon's verbs. An unknown verb
// alone cannot establish a version mismatch.
func StaleDaemonError(verb string, err error) error {
	var call *VerbCallError
	if !errors.As(err, &call) || call.Code != ErrVerbUnknownVerb {
		return nil
	}
	if !verbKnown(verb) || (call.Hint != nil && call.Hint.Param != "") {
		return nil
	}
	return errfmt.Errorf("the daemon does not recognize %s. Run 'tuios list-verbs' to check the available commands", verb)
}
