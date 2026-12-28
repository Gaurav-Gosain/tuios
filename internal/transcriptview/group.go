package transcriptview

import (
	"cmp"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

// WorkStep holds a step and its associated result and images.
type WorkStep struct {
	Entry
	Result *Entry
	Images []Entry
}

func lineCount(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
}

func readLines(result *Entry) int {
	if result == nil {
		return -1
	}
	if result.OutputLines != nil {
		return *result.OutputLines
	}
	if result.Truncated || result.Text == "" {
		return -1
	}
	return lineCount(result.Text)
}

func lineWords(n int) string {
	s := itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s + plural.Word(n, " line", " lines")
}

// GroupParts describes consecutive completed steps. An empty verb means the
// caller should show the steps separately. Missing counts suppress the total.
func GroupParts(steps []WorkStep) (verb, object, result string) {
	if len(steps) < 2 {
		return "", "", ""
	}
	first := &steps[0]
	action := ToolAction(first.Tool, first.Diff != nil)
	seen := make(map[string]bool)
	complete := true
	var lines, added, removed int
	for i := range steps {
		s := &steps[i]
		if s.Kind != KindToolCall || s.Status != StatusOK || s.Truncated || len(s.Calls) > 0 || len(s.Images) > 0 ||
			s.Created != first.Created || ToolAction(s.Tool, s.Diff != nil) != action {
			return "", "", ""
		}
		target := s.Target
		switch action {
		case ActionRead:
			n := readLines(s.Result)
			complete = complete && n >= 0
			lines += n
		case ActionEdit:
			if s.Diff != nil {
				target = cmp.Or(s.Diff.File, target)
				added += s.Diff.Added
				removed += s.Diff.Removed
			} else {
				complete = false
			}
		case ActionCommand:
			target = s.ExactCommand()
			if target != first.ExactCommand() || s.Description != "" {
				return "", "", ""
			}
		case ActionSearch, ActionWeb:
			if s.Tool != first.Tool {
				return "", "", ""
			}
		default:
			return "", "", ""
		}
		if target == "" {
			return "", "", ""
		}
		seen[target] = true
	}
	verb, object = StepParts(&first.Entry, StepDone)
	if len(seen) == 1 {
		object += ", " + times(len(steps))
	} else {
		switch action {
		case ActionRead, ActionEdit:
			object = plural.Count(len(seen), "file")
		case ActionSearch:
			verb, object = "Searched", times(len(steps))
		case ActionWeb:
			verb, object = "Used the web", times(len(steps))
		}
	}
	if complete {
		switch action {
		case ActionRead:
			result = lineWords(lines)
		case ActionEdit:
			result = StepResult(&Entry{Diff: &Diff{Added: added, Removed: removed}}, nil)
		}
	}
	return verb, object, result
}
