package daemonclient

import "errors"

// Error codes a client tests for. internal/session defines the rest and
// these under the same names.
const (
	// ErrVerbUnknownVerb reports a verb the daemon does not have.
	ErrVerbUnknownVerb = "unknown_verb"
	// ErrVerbProtocolMismatch reports that the caller's protocol version is
	// outside the range the daemon accepts. Only the hello verb produces it.
	ErrVerbProtocolMismatch = "protocol_mismatch"
	// ErrVerbTooManyConnections is the verb error a JSON client gets when the
	// daemon refuses its connection over the cap.
	ErrVerbTooManyConnections = "too_many_connections"
	// ErrVerbNotHuman refuses a verb of the person's to a caller whose nonce
	// proves no person attached now. The daemon did nothing.
	ErrVerbNotHuman = "not_human"
	// ErrVerbConditionFailed refuses a call whose if_ condition does not hold
	// now. The daemon did nothing, and the hint names the parameter.
	ErrVerbConditionFailed = "condition_failed"
	// ErrVerbUpgradeTryAgain refuses a call that came while a live upgrade
	// was under way. The daemon did not run it.
	ErrVerbUpgradeTryAgain = "upgrade_try_again"
)

// ErrTooManyConnections is the error a client gets when the daemon refused
// its connection over the cap.
var ErrTooManyConnections = errors.New("the tuios daemon has too many connections")
