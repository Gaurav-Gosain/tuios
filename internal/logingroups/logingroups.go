// Package logingroups tells whether this process lacks groups that its user
// joined after the process started.
//
// Linux gives a process its supplementary groups at login, and only root can
// change them later. A long-running daemon keeps the groups of the login that
// started it, and so do the panes it starts. After usermod -aG, a new login
// has the new group and the daemon does not.
package logingroups

import (
	"os/user"
	"slices"
	"strconv"
)

// Diff returns the ids in want that are not in have, in the order of want.
// An id that does not parse is skipped.
func Diff(have []int, want []string) []int {
	var out []int
	for _, s := range want {
		id, err := strconv.Atoi(s)
		if err != nil || id < 0 || slices.Contains(have, id) || slices.Contains(out, id) {
			continue
		}
		out = append(out, id)
	}
	return out
}

// Names returns the group name of each id, or the id itself when the group
// has no name.
func Names(ids []int) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		s := strconv.Itoa(id)
		if g, err := user.LookupGroupId(s); err == nil && g.Name != "" {
			s = g.Name
		}
		out = append(out, s)
	}
	return out
}
