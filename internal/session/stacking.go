package session

import (
	"cmp"
	"slices"
)

func restackLocked(state *SessionState) {
	order := make([]int, len(state.Windows))
	for i := range order {
		order[i] = i
	}
	focused := func(i int) bool { return state.Windows[i].ID == state.FocusedWindowID }
	slices.SortStableFunc(order, func(a, b int) int {
		x, y := &state.Windows[a], &state.Windows[b]
		switch {
		case x.IsFloating != y.IsFloating:
			if y.IsFloating {
				return -1
			}
			return 1
		case focused(a):
			return 1
		case focused(b):
			return -1
		}
		return cmp.Compare(x.Z, y.Z)
	})
	for z, i := range order {
		state.Windows[i].Z = z
	}
}
