package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const accessAskTimeout = 5 * time.Second

var accessAskVerbs = []string{
	"reply-approval", "respond", "dismiss-attention", "answer-ask", "queue-prompt", "cancel-queued", "release-agent-message",
	"set-task-stage", "claim-task", "add-task",
}

type machineAccessErr struct {
	*session.VerbCallError
	refused bool
}

func (e *machineAccessErr) Unwrap() error { return e.VerbCallError }

func asksForAccess(call inboxVerbCall) inboxVerbCall {
	return func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		raw, err := call(verb, params, timeout)
		nonce, _ := params["human_nonce"].(string)
		ce, ok := errors.AsType[*session.VerbCallError](err)
		if !ok || nonce == "" || ce.Code != session.ErrVerbForbidden || ce.Hint == nil || len(ce.Hint.Missing) == 0 || !slices.Contains(accessAskVerbs, verb) {
			return raw, err
		}
		refused := false
		for _, access := range ce.Hint.Missing {
			got, askErr := call("request-access", map[string]any{"access": access, "human_nonce": nonce}, accessAskTimeout)
			var res struct {
				Status string `json:"status"`
			}
			if askErr != nil || jsonx.Unmarshal(got, &res) != nil {
				return raw, err
			}
			refused = refused || res.Status == session.AccessRefused
		}
		return raw, &machineAccessErr{VerbCallError: ce, refused: refused}
	}
}

func machineAccessText(e *machineAccessErr, host string) string {
	where := printableTitle(host)
	does := make([]string, 0, len(e.Hint.Missing))
	for _, c := range e.Hint.Missing {
		does = append(does, session.MachineAccessWords(c))
	}
	what := strings.Join(does, " or ")
	if e.refused {
		return where + " does not let this machine " + what + ". The answer there was No. To change it, open Settings, Daemon, Access on " + where + "."
	}
	return where + " does not let this machine " + what + " yet. tuios asked there. Choose Yes on " + where + ", then try again."
}
