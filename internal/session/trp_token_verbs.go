package session

import (
	"bytes"
	"encoding/json"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type tokenParam uint8

const (
	tokInert tokenParam = iota + 1
	tokSession
	tokSessionID
	tokPane
	tokRefused
)

const (
	tI = tokInert
	tS = tokSession
	tD = tokSessionID
	tP = tokPane
	tX = tokRefused
)

var tokenVerbParams = map[string]map[string]tokenParam{
	"hello":           {"client": tI, "version": tI, "protocol": tI, "term": tI, "color_term": tI},
	"list-verbs":      {"verb": tI},
	"list-keys":       {},
	"trp-pin":         {},
	"unsubscribe":     {},
	"session-info":    {"session": tS},
	"list-windows":    {"session": tS, "rail": tI, "foreground": tI},
	"get-window":      {"session": tS, "window": tP},
	"list-workspaces": {"session": tS},
	"layout-tree":     {"session": tS, "workspace": tI},
	"capture-pane": {"session": tS, "window": tP, "source": tI, "styled": tI, "scrollback": tI, "ansi": tI, "resolved": tI,
		"palette": tI, "lines": tI, "commands": tI, "start": tI, "end": tI, "unwrap": tI, "trim": tI},
	"get-agent-state":      {"session": tS, "window": tP},
	"crew-map":             {"session": tS, "all_sessions": tX, "watch": tI},
	"list-agents":          {"session": tS, "all": tI, "all_sessions": tX, "select": tX},
	"agent-activity":       {"session": tS, "window": tP, "since": tI, "since_seq": tI, "limit": tI, "recap": tI},
	"pane-history":         {"session": tS, "window": tP, "before": tI, "count": tI},
	"peek-prompt":          {"session": tS, "window": tP},
	"read-agent":           {"session": tS, "window": tP, "list": tI, "turn": tI, "earlier": tI, "answer_to": tI, "wait": tI, "timeout": tI},
	"explain-agent-screen": {"session": tS, "window": tP, "harness": tI, "lines": tI},
	"command-history":      {"session": tS, "window": tP, "limit": tI, "query": tI},
	"get-note":             {"session": tS, "window": tP},
	"read-agent-messages": {"session": tS, "to": tP, "unread": tI, "notices": tI, "peek": tI, "thread": tI, "limit": tI,
		"archive": tI},
	"subscribe": {"session": tS, "window": tP, "types": tI, "queue": tI, "after_seq": tI, "boot_id": tI, "hosts": tX},
	"stream-pane": {"session": tS, "session_id": tD, "window": tP, "from_seq": tI, "boot_id": tI, "lease_cols": tI,
		"lease_rows": tI, "fit": tI, "yield": tI, "repaint_on_resize": tI, "row_ids": tI, "images": tI, "cell_width": tI,
		"cell_height": tI, "viewer": tI},
	"report-viewer": {"session": tS, "window": tP, "viewer": tI},
	"wait-for": {"condition": tI, "session": tS, "window": tP, "any_session": tX, "pattern": tI, "source": tI, "new": tI,
		"idle": tI, "until": tI, "thread": tI, "command_seq": tI, "command_id": tI, "timeout": tI, "select": tX, "under": tX, "every": tI,
		"name": tX, "pid": tX, "path": tX, "conditions": tX, "after": tX},
	"list-tasks": {"session": tS, "stage": tI, "holder": tP, "open": tI, "project": tX, "hosts": tX, "all_sessions": tX},
	"get-task":   {"session": tS, "id": tI},
	"send-text":  {"session": tS, "window": tP, "text": tI, "paste": tI, "submit": tI, "wait": tI, "allow_blocked": tI, "expect": tI},
	"send-keys": {"session": tS, "window": tP, "keys": tI, "literal": tI, "raw": tI, "repeat": tI,
		"allow_blocked": tI, "expect": tI},
	"steer-agent": {"session": tS, "window": tP, "text": tI, "queued_id": tX, "human_nonce": tX, "expect": tI},
	"stop-turn":   {"session": tS, "window": tP},
	"queue-prompt": {"replace_id": tX, "original": tX, "check_images": tI, "session": tS, "window": tP, "text": tI, "parts": tI, "human_nonce": tI, "from": tP, "client_id": tI,
		"expect": tI, "host": tX},
	"ask-agent": {"session": tS, "window": tP, "from": tP, "from_host": tX, "text": tI, "ready_timeout": tI, "settle": tI,
		"timeout": tI, "lines": tI, "force": tI, "allow_blocked": tI, "stall_timeout": tI, "select": tX, "confirm": tX},
	"run": {"session": tS, "window": tP, "command": tI, "args": tI, "timeout": tI, "lines": tI},
	"respond": {"session": tS, "window": tP, "action": tI, "value": tI, "prompt_id": tI, "human_nonce": tI,
		"timeout": tI, "risk_ack": tI, "expect": tI},
	"clear-history": {"session": tS, "window": tP, "screen": tI},
	"set-note":      {"session": tS, "window": tP, "note": tI},
	"cancel-queued": {"session": tS, "window": tP, "id": tI, "all": tI, "if_no_question": tI, "expect": tI, "human_nonce": tI, "host": tX},
	"send-agent-message": {"delivery_id": tX, "session": tS, "to": tP, "from": tP, "from_host": tX, "subject": tI, "text": tI, "parts": tI,
		"reply_to": tI, "attachments": tX, "human_nonce": tI, "host": tX, "select": tX, "confirm": tX},
}

func (d *Daemon) holdTokenParams(verb string, pa *paneAuth, params json.RawMessage) *verbError {
	deny := func(why string) *verbError { return d.grantForbidden(verb, pa, why) }
	roles, ok := tokenVerbParams[verb]
	if !ok {
		return deny("an agent token without the admin grant cannot call " + verb)
	}
	var m map[string]json.RawMessage
	if len(bytes.TrimSpace(params)) > 0 {
		if err := jsonx.Unmarshal(params, &m); err != nil {
			return invalidParam("params", "params must be an object")
		}
	}
	sess := d.manager.GetSessionByID(pa.sessionID)
	for name, raw := range m {
		role, ok := roles[name]
		if !ok {
			return deny("an agent token cannot give " + name + " to " + verb)
		}
		if role == tokInert || tokenParamEmpty(raw) {
			continue
		}
		if role == tokRefused {
			return deny(name + " reaches past the session of the token")
		}
		var s string
		if err := jsonx.Unmarshal(raw, &s); err != nil {
			return invalidParam(name, name+" must be a string")
		}
		if sess == nil {
			return deny("the session of the token is gone")
		}
		switch role {
		case tokSession:
			if got, _ := d.manager.ResolveSession(s); got == nil || got.ID != sess.ID {
				return deny("session " + echoName(s) + " is not the session of the token")
			}
		case tokSessionID:
			if s != sess.ID {
				return deny(name + " names a session other than the session of the token")
			}
		case tokPane:
			if s == pa.window {
				continue
			}
			if _, err := findWindowStateIndex(sess.GetState().Windows, s); err != nil {
				return deny("pane " + echoName(s) + " is not in the session of the token")
			}
		}
	}
	return nil
}

func tokenParamEmpty(raw json.RawMessage) bool {
	switch string(bytes.TrimSpace(raw)) {
	case "", "null", "false", "0", `""`, "[]", "{}":
		return true
	}
	return false
}

func tokenSender(cs *connState) string {
	if cs == nil {
		return ""
	}
	ta := cs.tokenBound.Load()
	if ta == nil {
		return ""
	}
	return "token:" + ta.label
}
