package transcriptview

import "strings"

// FailureLine returns the first diagnostic, or the first nonempty line if
// the tool does not mark its errors. For a Go test it is what the test said,
// and its name when it said nothing.
func FailureLine(output string) string {
	first := ""
	for line := range strings.Lines(FailureOutput(output)) {
		line, _, _ = strings.Cut(strings.TrimSpace(line), "\r")
		switch {
		case line == "":
		case first != "":
			if strings.HasPrefix(line, "--- FAIL:") {
				return first
			}
			return line
		case strings.HasPrefix(line, "--- FAIL:"):
			first = line
		default:
			return line
		}
	}
	return first
}

// FixedLater reports whether a later run in this turn fixed step i.
// The index uses the same slice as Turns.
func (t *Turn) FixedLater(i int) bool {
	_, ok := t.FixedBy[i]
	return ok
}
