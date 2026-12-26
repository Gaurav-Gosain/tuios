package config

import (
	"fmt"
	"strconv"
	"strings"
)

var numberedDescriptions = map[string]map[string]string{
	ScopeSidebar:        {"jump_": "Jump to session %s in the rail"},
	ScopePrefixMinimize: {"minimize_prefix_restore_": "Restore minimized window %s"},
	ScopePrefixWorkspce: {
		"workspace_prefix_switch_": "Switch to workspace %s",
		"workspace_prefix_move_":   "Move the window to workspace %s",
	},
	ScopeWindowMode: {"restore_minimized_": "Restore minimized window %s"},
}

// ScopedDescription is the description of action as it acts in scope: the
// scope's own text when it has one, then ActionDescriptions, then the action
// name with its underscores opened.
func ScopedDescription(scope, action string, workspaceOffset int) string {
	if number, ok := workspaceActionNumber(action); ok && workspaceOffset != 0 {
		return strings.Replace(ScopedDescription(scope, action, 0), strconv.Itoa(number), strconv.Itoa(number-workspaceOffset), 1)
	}
	if d := scopedDescriptionsMap()[scope][action]; d != "" {
		return d
	}
	for prefix, format := range numberedDescriptions[scope] {
		if n, ok := strings.CutPrefix(action, prefix); ok && len(n) == 1 && n[0] >= '0' && n[0] <= '9' {
			return fmt.Sprintf(format, n)
		}
	}
	return describeAction(action)
}
