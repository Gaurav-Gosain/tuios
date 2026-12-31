package harness

import "strings"

// AntigravityRating reports a possible rating and whether the complete
// skip control is visible directly above an empty composer.
func AntigravityRating(rows []string) (visible, skip bool) {
	n := len(rows)
	for i := n - 1; i >= max(0, n-10); i-- {
		choices := strings.Join(strings.Fields(rows[i]), " ")
		if !strings.Contains(choices, "0 Skip") {
			continue
		}
		if i == 0 || i+5 != n || !strings.HasPrefix(rows[i+1], "───") || strings.TrimSpace(rows[i+2]) != ">" ||
			!strings.HasPrefix(rows[i+3], "───") || !strings.HasPrefix(strings.TrimSpace(rows[i+4]), "? for shortcuts") {
			return true, false
		}
		switch strings.TrimSpace(rows[i-1]) {
		case "How would you rate this response?", "How would you rate this conversation?", "How is Antigravity doing this session?":
		default:
			return true, false
		}
		switch choices {
		case "1 Bad 2 Okay 3 Good 0 Skip", "1 Bad 2 OK 3 Good 0 Skip", "1 2 3 0 Skip":
			return true, true
		}
		return true, false
	}
	return false, false
}
