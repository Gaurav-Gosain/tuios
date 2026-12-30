package harness

import (
	"slices"
	"strings"
)

var recapWatch = lazyRE(`^\s*[›»]?\s*(?:1\.\s*)?Watch now$`)
var recapDismiss = lazyRE(`^\s*[›»]?\s*(?:2\.\s*)?Don['’]t ask again for 2026$`)

// Codex accepts typing in the composer while its Recap offer is visible.
// Only remove the complete offer above the composer. Keep all other forms.
func (m *Manifest) withoutRecap(tail, shown []string) ([]string, []string) {
	if m.ID != "codex" || len(tail) < 5 {
		return tail, shown
	}
	top := m.Box.markerRow(tail)
	for i := top - 4; i >= max(0, len(tail)-m.Screen.Lines); i-- {
		if strings.TrimSpace(tail[i]) != "Your 2026 Codex Recap" ||
			!recapWatch().MatchString(tail[i+1]) || !recapDismiss().MatchString(tail[i+2]) ||
			!strings.HasPrefix(strings.TrimSpace(tail[i+3]), "↑↓ choose · enter select · esc dismiss") {
			continue
		}
		if len(shown) == len(tail) {
			shown = slices.Concat(shown[:i], shown[i+4:])
		}
		return slices.Concat(tail[:i], tail[i+4:]), shown
	}
	return tail, shown
}
