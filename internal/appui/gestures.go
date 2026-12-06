package appui

import "slices"

// Gesture names, a closed list (KEYMAPS.md). A gesture the system owns,
// such as the back swipe from the left edge, is not in it.
const (
	GestureSwipeLeft   = "swipe_left"
	GestureSwipeRight  = "swipe_right"
	GestureSwipe2Left  = "swipe2_left"
	GestureSwipe2Right = "swipe2_right"
	GestureEdgeDown    = "edge_down"
	GestureLongPress   = "long_press"
	GesturePinchOut    = "pinch_out"
	GesturePinchIn     = "pinch_in"
	GesturePullDown    = "pull_down"
)

// GestureNames are the gestures a table may bind.
var GestureNames = []string{
	GestureSwipeLeft, GestureSwipeRight, GestureSwipe2Left, GestureSwipe2Right,
	GestureEdgeDown, GestureLongPress, GesturePinchOut, GesturePinchIn, GesturePullDown,
}

// GestureScope is where a gesture is made.
type GestureScope int

// The scopes.
const (
	// ScopePane is a pane's terminal.
	ScopePane GestureScope = iota
	// ScopeInbox is a row of the Inbox.
	ScopeInbox
	// ScopeList is any list.
	ScopeList
	// ScopeAny is every screen.
	ScopeAny
)

// GestureScopes says where each action a gesture can run applies. The
// action ids are those of the keybind registry and the key bar, so a key
// bar button and a gesture that name one id do one thing.
var GestureScopes = map[string]GestureScope{
	"next_window":      ScopePane,
	"prev_window":      ScopePane,
	"next_session":     ScopePane,
	"prev_session":     ScopePane,
	"copy_mode":        ScopePane,
	"gui_font_bigger":  ScopePane,
	"gui_font_smaller": ScopePane,
	"inbox_allow":      ScopeInbox,
	"inbox_dismiss":    ScopeInbox,
	"refresh":          ScopeList,
	"gui_inbox":        ScopeAny,
}

// DefaultGestures is the gestures table of KEYMAPS.md: action id to the
// gestures that run it.
var DefaultGestures = map[string][]string{
	"next_window":      {GestureSwipeLeft},
	"prev_window":      {GestureSwipeRight},
	"next_session":     {GestureSwipe2Left},
	"prev_session":     {GestureSwipe2Right},
	"gui_inbox":        {GestureEdgeDown},
	"copy_mode":        {GestureLongPress},
	"gui_font_bigger":  {GesturePinchOut},
	"gui_font_smaller": {GesturePinchIn},
	"inbox_allow":      {GestureSwipeRight},
	"inbox_dismiss":    {GestureSwipeLeft},
	"refresh":          {GesturePullDown},
}

// GestureAction is the action a gesture runs in a scope, by table, or ""
// for none. An action of ScopeAny answers in every scope, after the
// scope's own.
func GestureAction(table map[string][]string, scope GestureScope, gesture string) string {
	if gesture == "" {
		return ""
	}
	var any string
	ids := make([]string, 0, len(table))
	for id := range table {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if !slices.Contains(table[id], gesture) {
			continue
		}
		switch GestureScopes[id] {
		case scope:
			return id
		case ScopeAny:
			any = id
		}
	}
	return any
}
