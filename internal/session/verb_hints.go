package session

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"

	"github.com/Gaurav-Gosain/tuios/internal/shquote"
)

// The closed value sets the protocol accepts. They are the single source of
// truth for both the list-verbs parameter schema and the "accepted" field on an
// invalid_params hint, so the two can never drift apart.
var (
	captureSources = []string{"visible", "recent", captureLastCommand}
	// retiredCaptureSources maps a capture source that was once accepted to the
	// reason it no longer is, so the rejection can say what happened rather than
	// only listing what is allowed. "recent-unwrapped" was documented as reserved
	// and behaved as a silent alias for "recent"; the emulator does not record
	// which rows are soft wrapped (the scrollback wrap flag is written as a
	// constant and the live screen carries none), so unwrapping cannot be
	// implemented without guessing at row boundaries.
	// WaitConditionNames are the conditions wait-for understands. It is exported
	// so the CLI offers exactly this set and cannot drift from the daemon's.
	WaitConditionNames = []string{"session-exists", "window-output", "window-exit", "window-idle", "agent-state", "agent-message", waitCommandFinished, "hold-released", waitPid, waitFile, waitChanged, "any"}

	retiredCaptureSources = map[string]string{
		"recent-unwrapped": "unwrapped capture is not implemented. It returned the same physical rows as \"recent\" without unwrapping them",
	}
	waitConditions = WaitConditionNames
	// EventTypeNames are the event types a subscribe filter can name. It is
	// exported so the CLI completes exactly this set.
	EventTypeNames = []string{
		EventWindowCreated, EventWindowClosed, EventWindowExit, EventWindowRetitled,
		EventWindowFocused, EventWindowForeground, EventWindowCwd, EventWindowMoved, EventWindowMinimized, EventWindowRestored,
		EventWorkspaceSwitched, EventWorkspaceRenamed, EventLayoutChanged, EventAgentState, EventAgentSeen, EventAgentMeta, EventAgentMessage,
		EventOutput, EventBell, EventNotification, EventModeChanged,
		EventSessionCreated, EventSessionClosed, EventSessionLabelled, EventClientSessionChanged, EventGap, EventAttention,
		EventHostChanged, EventPrompt, EventCommandStarted, EventCommandFinished,
		EventAgentActivity, EventTranscript, EventTransfer, EventTransferProgress, EventTransferFile,
		EventDaemonUpgraded,
		EventTML, EventTMLSurface, EventTaskClaimed, EventTaskFinished, EventTaskChanged, EventTaskDispatch, EventFanVerdict, EventOptionSet,
		EventKeepAwake, EventWorktreeRemoved, EventTheme, EventHoldChanged, EventPluginUI,
	}
	knownEventTypes = EventTypeNames
)

// VerbHint is the structured remedy attached to an error envelope. See
// daemonclient.VerbHint.
type VerbHint = daemonclient.VerbHint

func hintEmpty(h *VerbHint) bool {
	return h == nil || (h.Verb == "" && h.Command == "" && h.Param == "" &&
		len(h.Accepted) == 0 && h.DidYouMean == "" && len(h.Available) == 0 && h.Detail == "" && h.Confirm == "" &&
		len(h.Missing) == 0 && h.Table == "" && h.Host == "")
}

//go:noinline
func withDetail(message, detail string) string {
	if detail == "" {
		return message
	}
	return strings.TrimSuffix(message, ".") + ". " + detail
}

func hintedVerbError(code, message string, hint *VerbHint) *verbError {
	e := newVerbError(code, message)
	if !hintEmpty(hint) {
		e.Hint = hint
	}
	return e
}

func verbErrDetail(code, message, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Detail: detail})
}

func verbErrParam(code, message, param, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Param: param, Detail: detail})
}

func verbErrParamOnly(code, message, param string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Param: param})
}

func verbErrCmd(code, message, command, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Command: command, Detail: detail})
}

func verbErrParamCmd(code, message, param, command, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Param: param, Command: command, Detail: detail})
}

func verbErrVerb(code, message, verb, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Verb: verb, Detail: detail})
}

func verbErrParamVerb(code, message, param, verb, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Param: param, Verb: verb, Detail: detail})
}

func verbErrCmdVerb(code, message, command, verb, detail string) *verbError {
	return hintedVerbError(code, message, &VerbHint{Command: command, Verb: verb, Detail: detail})
}

//go:noinline
func invalidParam(param, message string, accepted ...string) *verbError {
	return hintedVerbError(ErrVerbInvalidParams, message, &VerbHint{
		Param:    param,
		Accepted: accepted,
		Verb:     "list-verbs",
	})
}

func validateCaptureSource(source string) *verbError {
	if source == "" || slices.Contains(captureSources, source) {
		return nil
	}
	msg := "unknown capture source " + strconv.Quote(source)
	hint := &VerbHint{
		Param:    "source",
		Accepted: captureSources,
		Verb:     "list-verbs",
	}
	if reason, retired := retiredCaptureSources[source]; retired {
		hint.DidYouMean = "recent"
		hint.Detail = reason
	} else {
		hint.DidYouMean = closestMatch(source, captureSources)
	}
	return hintedVerbError(ErrVerbInvalidParams, msg, hint)
}

const maxEchoedName = 128

//go:noinline
func echoName(name string) string {
	if name == "" {
		return `""`
	}
	if len(name) <= maxEchoedName {
		return name
	}
	return name[:maxEchoedName] + "... (" + strconv.Itoa(len(name)) + " bytes)"
}

// ClosestMatch is closestMatch for the CLI, so a misspelled name gets the
// same suggestion whether the daemon or the command line is the one refusing
// it.
func ClosestMatch(target string, candidates []string) string {
	return closestMatch(target, candidates)
}

func closestMatch(target string, candidates []string) string {
	if target == "" || len(candidates) == 0 {
		return ""
	}
	limit := min(len(target)/4+1, 3)

	targetLen := utf8.RuneCountInString(target)

	if slices.Contains(candidates, target) {
		return ""
	}

	best := ""
	bestDist := limit + 1
	for _, c := range candidates {
		if diff := targetLen - utf8.RuneCountInString(c); diff > limit || diff < -limit {
			continue
		}
		d := editDistance(strings.ToLower(target), strings.ToLower(c))
		if d < bestDist || (d == bestDist && c < best) {
			bestDist = d
			best = c
		}
	}
	if bestDist > limit {
		return ""
	}
	return best
}

func editDistance(a, b string) int {
	ar := []rune(a)
	br := []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}

	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}

	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			cur[j] = min(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

func knownVerbNames() []string {
	names := make([]string, 0, len(verbRegistry()))
	for name := range verbRegistry() {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (d *Daemon) sessionNames() []string {
	infos := d.manager.ListSessions()
	names := make([]string, 0, len(infos))
	for _, info := range infos {
		names = append(names, info.Name)
	}
	sort.Strings(names)
	return names
}

func windowTargets(state *SessionState) []string {
	if state == nil {
		return nil
	}
	targets := make([]string, 0, len(state.Windows)*2)
	for _, w := range state.Windows {
		if w.ID != "" {
			targets = append(targets, w.ID)
		}
		name := w.CustomName
		if name == "" {
			name = w.Title
		}
		if name != "" && name != w.ID {
			targets = append(targets, name)
		}
	}
	sort.Strings(targets)
	return targets
}

func windowChoices(state *SessionState) []string {
	if state == nil {
		return nil
	}
	out := make([]string, 0, len(state.Windows))
	for _, w := range state.Windows {
		short := shortWindowID(w.ID)
		name := w.CustomName
		if name == "" {
			name = w.Title
		}
		switch {
		case name == "" || name == w.ID:
			out = append(out, short)
		case strings.Contains(name, short):
			out = append(out, name)
		default:
			out = append(out, name+" ("+short+")")
		}
	}
	sort.Strings(out)
	return out
}

func sessionArg(sess *Session) string {
	if sess == nil {
		return ""
	}
	return "-s " + shquote.Word(sess.Name())
}

//go:noinline
func paneArgs(sess *Session, windowID string) string {
	window := shortWindowID(windowID)
	if sess != nil {
		windows := sess.GetState().Windows
		if i, err := findWindowStateIndex(windows, windowID); err == nil {
			if name := windows[i].CustomName; name != "" {
				if j, err := findWindowStateIndex(windows, name); err == nil && j == i {
					window = name
				}
			}
		}
	}
	args := "-w " + shquote.Word(window)
	if s := sessionArg(sess); s != "" {
		args = s + " " + args
	}
	return args
}

// VerbErrorCodes returns every stable error code in the protocol's catalogue,
// in the order list-verbs publishes them. It is exported so a caller matching on
// codes, and the skill's own test, can check against the set rather than a copy
// of it that goes stale.
func VerbErrorCodes() []string {
	catalog := errorCodeCatalog()
	out := make([]string, 0, len(catalog))
	for _, e := range catalog {
		out = append(out, e.Code)
	}
	return out
}
