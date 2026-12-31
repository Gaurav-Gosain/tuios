package session

import (
	"encoding/json"
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/panescope"
)

const doubtDetail = "Nothing was changed. A terminal or an editor that was started from a pane is such a program. Its other commands work as before."

func (d *Daemon) mayBePane(cs *connState) bool {
	if cs == nil || cs.viaLink || cs.peerPID <= 0 || cs.peerPID == os.Getpid() {
		return false
	}
	if d.paneAuthority(cs) != nil || d.connFromPane(cs) {
		return false
	}
	if d.peerChanged(cs) {
		return true
	}
	if inPane := d.scopeOfPeer.Load(); inPane != nil {
		return (*inPane)(cs.peerPID)
	}
	return panescope.MayHold(cs.peerPID)
}

func changesAccess(verb string, params json.RawMessage) bool {
	switch verb {
	case "set-pane-grants", "set-lead-answers", "let-lead-answer", "remove-access",
		"trp-token-folders", "trp-token-create", "env-approve", "apply-config":
		return true
	case "trusted-repos", "set-task-dispatch", "set-option":
	default:
		return false
	}
	var p struct {
		Action string `json:"action"`
		Key    string `json:"key"`
	}
	if len(params) > 0 && jsonx.Unmarshal(params, &p) != nil {
		return false
	}
	switch verb {
	case "trusted-repos":
		return p.Action != "" && p.Action != "list"
	case "set-task-dispatch":
		return p.Action == dispatchActionVerify
	}
	_, path, _ := resolveOptionPath(p.Key)
	return path == optionAgentsEnabled
}

func (d *Daemon) checkAccessCaller(cs *connState, verb string, params json.RawMessage) *verbError {
	if cs == nil || !changesAccess(verb, params) || !d.mayBePane(cs) {
		return nil
	}
	LogBasic("Client %s (pid %d) refused %s: it may have started in a pane", cs.clientID, cs.peerPID, verb)
	return doubtError(ErrVerbForbidden, verb+" is refused")
}

func doubtError(code, what string) *verbError {
	return hintedVerbError(code, doubtText(what), &VerbHint{Detail: doubtDetail})
}

func doubtText(what string) string {
	return what + ": this program may have been started from a pane, and tuios cannot tell it from a program in a pane. Do it in a terminal that you open from the desktop or over SSH"
}
