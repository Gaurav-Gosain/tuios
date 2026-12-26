package session

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func (d *Daemon) holdMailSend(pa *paneAuth, params json.RawMessage, deny func(string) *verbError) (json.RawMessage, *verbError) {
	m, verr := paramsObject(params)
	if verr != nil {
		return nil, verr
	}
	str := func(name string) string {
		var s string
		if raw, ok := m[name]; ok {
			_ = jsonx.Unmarshal(raw, &s)
		}
		return s
	}
	set := func(name, value string) {
		raw, _ := jsonx.Marshal(value)
		m[name] = raw
	}
	if h := str("host"); h != "" && h != "local" {
		return nil, deny("host " + echoName(h) + " is another machine, and the mail grant reaches the sessions of this daemon only")
	}
	switch f := str("from"); f {
	case "", pa.window:
	default:
		return nil, deny("from must be the caller's own window " + shortWindowID(pa.window) + ", or omitted: mail is sent as the pane that sends it")
	}
	set("from", pa.window)
	if pa.via == viaToken {
		if str("select") != "" {
			return nil, deny("select reaches agents in every session, and an agent token mails the session of the token only")
		}
		if s := str("session"); s != "" {
			if got, _ := d.manager.ResolveSession(s); got == nil || got.ID != pa.sessionID {
				return nil, deny("session " + echoName(s) + " is not the session of the token")
			}
		}
	}
	if str("select") == "" && str("session") == "" {
		set("session", pa.session)
	}
	out, err := jsonx.Marshal(m)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, "could not encode params")
	}
	return out, nil
}

func (d *Daemon) holdMailListing(pa *paneAuth, params json.RawMessage, deny func(string) *verbError) (out json.RawMessage, verr *verbError, held bool) {
	m, verr := paramsObject(params)
	if verr != nil {
		return nil, verr, true
	}
	var p struct {
		Session     string `json:"session"`
		All         bool   `json:"all"`
		AllSessions bool   `json:"all_sessions"`
		Select      string `json:"select"`
	}
	_ = jsonx.Unmarshal(params, &p)
	wide := p.AllSessions || (p.Select != "" && p.Session == "")
	if pa.via == viaToken {
		if wide {
			return nil, deny("an agent token lists the agents of the session of the token only"), true
		}
		if p.Session != "" {
			if got, _ := d.manager.ResolveSession(p.Session); got == nil || got.ID != pa.sessionID {
				return nil, deny("session " + echoName(p.Session) + " is not the session of the token"), true
			}
		}
	}
	session := p.Session
	if !wide {
		if session == "" {
			session = pa.session
		}
		if d.paneReads(pa, session) {
			return nil, nil, false
		}
	}
	if p.All {
		return nil, deny("all lists every window, and beyond the sessions the pane may read the mail grant lists agent panes only"), true
	}
	if !wide {
		s, _ := jsonx.Marshal(session)
		m["session"] = s
	}
	out, err := jsonx.Marshal(m)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, "could not encode params"), true
	}
	return out, nil, true
}

func (d *Daemon) paneReads(pa *paneAuth, session string) bool {
	return pa.grants.Has(GrantRead) && d.sessionInScope(pa.session, session)
}

func listingPane(cs *connState) *paneAuth {
	pa := cs.paneViewOrNil()
	if pa == nil || pa.plugin != "" || pa.grants.Has(GrantAdmin) {
		return nil
	}
	return pa
}

var mailListingFields = []string{"session", "window_id", "name", "state", "harness_id"}

func mailListingRow(row map[string]any) map[string]any {
	out := make(map[string]any, len(mailListingFields)+1)
	for _, k := range mailListingFields {
		if v, ok := row[k]; ok {
			out[k] = v
		}
	}
	out["limited"] = true
	return out
}

func (d *Daemon) mailOnlyPane(cs *connState, session string) *paneAuth {
	pa := listingPane(cs)
	if pa == nil || !pa.grants.Has(GrantMail) || d.paneWriteReach(pa, session) == "" {
		return nil
	}
	return pa
}

func (d *Daemon) mailAttachmentRefusal(pa *paneAuth, path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	if pa.sessionID != "" && d.stash.owns(pa.sessionID, path) {
		return ""
	}
	if dir := d.paneFolder(pa); dir != "" && pathUnder(realPath(filepath.Clean(path)), dir) {
		return ""
	}
	return "the mail grant attaches only files inside the pane's own folder or its session's stash to mail for another session"
}

func paramsObject(params json.RawMessage) (map[string]json.RawMessage, *verbError) {
	var m map[string]json.RawMessage
	if len(strings.TrimSpace(string(params))) > 0 {
		if err := jsonx.Unmarshal(params, &m); err != nil {
			return nil, invalidParam("params", "params must be an object")
		}
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	return m, nil
}

func (d *Daemon) mailWakeRefusal(pa *paneAuth, sess *Session, target *WindowState) string {
	if pa.grants.Has(GrantRespond) || target.ID == pa.window {
		return ""
	}
	if d.agentsOff.Load() {
		return "the agent features are off, so tuios cannot see whether window " + shortWindowID(target.ID) + " is waiting on a prompt"
	}
	if target.AgentState == AgentStateNeedsInput || sess.promptStillShown(target) {
		return "window " + shortWindowID(target.ID) + " may be waiting on a prompt, and the wake line would answer it"
	}
	return ""
}
