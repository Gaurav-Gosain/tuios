package daemonclient

import (
	"encoding/json"
	"errors"
	"maps"
	"time"
)

const oldDaemonLimit = 30 * time.Second

// Caller is the part of a VerbClient that CallWithin needs.
type Caller interface {
	CallWithTimeout(verb string, params any, timeout time.Duration) (json.RawMessage, error)
}

// CallWithin runs a verb that takes wait_ms, the time the daemon may wait for
// the other machines. The call itself ends slack later. A daemon from before
// wait_ms refuses it, and then gets the call without it.
func CallWithin(c Caller, verb string, params map[string]any, wait, slack time.Duration) (json.RawMessage, error) {
	wait = max(wait, 0)
	ask := map[string]any{"wait_ms": wait.Milliseconds()}
	maps.Copy(ask, params)
	raw, err := c.CallWithTimeout(verb, ask, wait+slack)
	if call, ok := errors.AsType[*VerbCallError](err); ok && call.Code == "invalid_params" && call.Hint != nil && call.Hint.Param == "wait_ms" {
		return c.CallWithTimeout(verb, params, oldDaemonLimit)
	}
	return raw, err
}
