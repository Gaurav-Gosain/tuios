package trplink

import (
	"strings"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
)

// The reasons a TRP server gives when it refuses or ends something after the
// sign-in. Each is the start of the text on the wire: a hint or a value can
// come after it. Clients of every version compare them, so do not change one.
const (
	ReasonLinkOnly    = "this key may open host link streams only"
	ReasonSessions    = "this key holds too many sessions on the server"
	ReasonVerbs       = "this key runs too many verbs at the same time"
	ReasonConns       = "this key holds too many connections to the daemon"
	ReasonAttaches    = "this key holds too many attaches"
	ReasonMemory      = "the attaches of this key use all the memory the server allows"
	ReasonSessionGone = "the server ended the session while the client resumed it"
	ReasonSessionEnd  = "the server ended the session"
	ReasonDaemonEnd   = "the daemon ended the attach"
	ReasonAttachEnd   = "the server ended the attach"
	ReasonDaemonDown  = "cannot reach the tuios daemon"
	ReasonFamily      = "the server does not take a stream of family "
	ReasonForwards    = "the session has too many forwards open"
	ReasonPort        = "nothing answers on port "
	ReasonTokenFamily = "an agent token cannot open a stream of family "
	ReasonTokenStream = "the agent token does not allow the stream "
	ReasonTokenPort   = "the agent token does not allow a forward to port "
	ReasonTokenGrants = "the daemon did not take the grants of the agent token"
)

const maxReason = 200

// CleanReason makes text of another machine safe to show: one line, with no
// control or invisible characters, cut at 200 characters.
func CleanReason(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), unicode.IsSpace(r):
			return ' '
		case invisible.Rune(r):
			return -1
		}
		return r
	}, s)
	rs := []rune(strings.Join(strings.Fields(s), " "))
	if len(rs) > maxReason {
		return string(rs[:maxReason]) + "..."
	}
	return string(rs)
}
