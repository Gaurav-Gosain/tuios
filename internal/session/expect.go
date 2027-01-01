package session

import (
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type paneExpect struct {
	Harness        string `json:"harness,omitempty"`
	AgentSessionID string `json:"agent_session_id,omitempty"`
	AtRest         bool   `json:"at_rest,omitempty"`
	NoQuestion     bool   `json:"no_question,omitempty"`
}

var expectNames = []string{"harness", "agent_session_id", "at_rest", "no_question"}

func (x *paneExpect) UnmarshalJSON(raw []byte) error {
	var names map[string]json.RawMessage
	if err := jsonx.Unmarshal(raw, &names); err != nil {
		return errors.New("expect must be an object")
	}
	for name := range names {
		if !slices.Contains(expectNames, name) {
			return errors.New("expect has no condition " + echoName(name))
		}
	}
	type plain paneExpect
	return jsonx.Unmarshal(raw, (*plain)(x))
}

func (x *paneExpect) needsWindow(window string) *verbError {
	if x != nil && window == "" {
		return invalidParam("expect", "name the pane with window: expect looks at one pane")
	}
	return nil
}

func (x *paneExpect) agentOnly() *paneExpect {
	if x == nil || x.Harness == "" && x.AgentSessionID == "" {
		return nil
	}
	return &paneExpect{Harness: x.Harness, AgentSessionID: x.AgentSessionID}
}

func expectFailed(name, message string) *verbError {
	return conditionFailed("expect."+name, message, "Read the state of the pane again, then decide.")
}

func (sess *Session) expectHarnessLocked(w WindowState) string {
	if !isAgentWindow(w) {
		return ""
	}
	return firstNonEmpty(w.AgentHarness, sess.agentClaims[w.ID].harness, w.AgentSessionHarness)
}

func (d *Daemon) expectLocked(sess *Session, x *paneExpect, w WindowState, found bool) *verbError {
	if x == nil {
		return nil
	}
	switch {
	case !found:
		return expectFailed("harness", "the pane is gone")
	case x.Harness != "" && !isAgentWindow(w):
		return expectFailed("harness", "the agent left the pane")
	case x.Harness != "" && sess.expectHarnessLocked(w) != x.Harness:
		return expectFailed("harness", "another agent is in the pane now")
	case x.AgentSessionID != "" && w.AgentSessionID != "" && w.AgentSessionID != x.AgentSessionID:
		return expectFailed("agent_session_id", "the pane has another conversation now")
	case x.NoQuestion && w.AgentState == AgentStateNeedsInput:
		return expectFailed("no_question", "the agent asks a question now")
	case x.AtRest && w.AgentState == AgentStateNeedsInput:
		return expectFailed("at_rest", "the agent asks a question now")
	case x.AtRest && isAgentWindow(w) && !fanReadyStates[w.AgentState.Name()]:
		switch w.AgentState {
		case AgentStateWorking:
			return expectFailed("at_rest", "the agent works now")
		case AgentStateErrored:
			return expectFailed("at_rest", "the agent reported an error")
		case AgentStateLimitReached:
			return expectFailed("at_rest", "the agent reached a limit")
		default:
			return expectFailed("at_rest", "the state of the agent is unknown")
		}
	}
	return nil
}

func (d *Daemon) expectRefusal(sess *Session, window string, x *paneExpect) *verbError {
	if x == nil {
		return nil
	}
	target, verr := d.expectNow(sess, window, x)
	if verr != nil {
		return verr
	}
	if isAgentWindow(target) && (x.AtRest || x.Harness != "") {
		condition := "at_rest"
		if x.Harness != "" {
			condition = "harness"
		}
		info, running := d.foregroundResolver(sess)(target.PTYID)
		if !running {
			return expectFailed(condition, "no program is in front")
		}
		shell := plainShell(info)
		if shell && info.group == nil {
			info.group = foregroundGroup(info.pid, agentGroupWalkLimit, agentGroupWalkDepth)
		}
		det, known := d.agentMatcher.identifyDetail(info)
		if shell && (!known || det.tier == identityHint) {
			return expectFailed(condition, "the pane shows a shell prompt")
		}
		if known && det.harness != "" && target.AgentHarness != "" && det.harness != target.AgentHarness {
			return expectFailed(condition, "another agent is in front")
		}
	}
	if !x.AtRest && !x.NoQuestion {
		return nil
	}
	name := "no_question"
	if x.AtRest {
		name = "at_rest"
	}
	if isAgentWindow(target) {
		if _, asks := screenBlocked(sess.GetPTY(target.PTYID), target.AgentHarness, d.agentMatcher.registry); asks {
			return expectFailed(name, "the agent asks a question now")
		}
		return nil
	}
	if x.AtRest {
		info, running := d.foregroundResolver(sess)(target.PTYID)
		if !running {
			return expectFailed(name, "tuios cannot identify the program in the pane")
		}
		if !info.atShell() || !plainShell(info) {
			return expectFailed(name, "a program runs in the pane now")
		}
	}
	return nil
}

func (d *Daemon) expectNow(sess *Session, window string, x *paneExpect) (target WindowState, verr *verbError) {
	sess.withWindowState(window, func(w WindowState, found bool) {
		w.AgentHarness = sess.expectHarnessLocked(w)
		target, verr = w, d.expectLocked(sess, x, w, found)
	})
	return target, verr
}

func (d *Daemon) writeExpecting(sess *Session, pty *PTY, x *paneExpect, data []byte) (int, error) {
	if x == nil {
		return pty.writeSoon(data, func() *verbError {
			d.noteTyped(pty, data)
			return nil
		}, nil)
	}
	return pty.writeSoon(data, func() *verbError {
		return d.expectRefusal(sess, pty.windowID, x)
	}, func() { d.noteTyped(pty, data) })
}

func (p *PTY) writeSoon(data []byte, check func() *verbError, after func()) (int, error) {
	var n int
	var err error
	p.deliveryHold.wait()
	const starts, refused = 1, 2
	var turn atomic.Int32
	over, asked := make(chan struct{}), time.Now()
	go func() {
		defer close(over)
		n, err = p.writeNow(data, func() *verbError {
			if !turn.CompareAndSwap(0, starts) {
				return paneBusyError(errPaneInputBusy)
			}
			return check()
		}, after)
	}()
	for {
		since := max(asked.UnixNano(), p.largeSince.Load())
		wait := time.Until(time.Unix(0, since).Add(paneWriteWait))
		if wait > 0 && !doneIn(over, wait) {
			continue
		}
		if wait <= 0 {
			if turn.CompareAndSwap(0, refused) {
				return 0, errPaneInputBusy
			}
			<-over
		}
		return n, err
	}
}

func (d *Daemon) expectSubmit(sess *Session, window string, x *paneExpect) *verbError {
	verr := d.expectRefusal(sess, window, x)
	if verr != nil {
		verr.Hint.Detail = "The text is in the input box and Enter was not sent. Look at the pane."
	}
	return verr
}
