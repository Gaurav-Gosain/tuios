package transcriptview

import "strings"

// FailureLine returns the first diagnostic, or the first nonempty line if
// the tool does not mark its errors.
func FailureLine(output string) string {
	line := oneLine(FailureOutput(output))
	line, _, _ = strings.Cut(line, "\r")
	return strings.TrimSpace(line)
}

// FixedLater reports whether a later run in this turn fixed step i.
// The index uses the same slice as Turns.
func (t *Turn) FixedLater(i int) bool {
	_, ok := t.FixedBy[i]
	return ok
}
