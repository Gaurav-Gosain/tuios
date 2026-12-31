package harness

import (
	"slices"
	"strings"
)

var recapTitle = lazyRE(`^Your ([0-9]{4}) Codex Recap$`)
var recapWatch = lazyRE(`^\s*[›»]?\s*(?:1\.\s*)?Watch now$`)
var recapDismiss = lazyRE(`^\s*[›»]?\s*(?:2\.\s*)?Don['’]t ask again for ([0-9]{4})$`)

func (m *Manifest) withoutRecap(tail, shown []string) ([]string, []string) {
	if m.ID != "codex" || len(tail) < 5 {
		return tail, shown
	}
	top := m.Box.markerRow(tail)
	for i := top - 4; i >= max(0, len(tail)-m.Screen.Lines); i-- {
		year := recapTitle().FindStringSubmatch(strings.TrimSpace(tail[i]))
		if year == nil ||
			!recapWatch().MatchString(tail[i+1]) ||
			!strings.HasPrefix(strings.TrimSpace(tail[i+3]), "↑↓ choose · enter select · esc dismiss") {
			continue
		}
		if dismiss := recapDismiss().FindStringSubmatch(tail[i+2]); dismiss == nil || dismiss[1] != year[1] {
			continue
		}
		if len(shown) == len(tail) {
			shown = slices.Concat(shown[:i], shown[i+4:])
		}
		return slices.Concat(tail[:i], tail[i+4:]), shown
	}
	return tail, shown
}
