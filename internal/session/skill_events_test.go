package session

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/skills"
)

var eventCell = regexp.MustCompile("`([a-z][a-z-]*)`")

func eventTableTypes(text string) []string {
	var types []string
	inTable := false
	for line := range strings.SplitSeq(text, "\n") {
		switch {
		case strings.HasPrefix(line, "| Type | When |"):
			inTable = true
		case inTable && strings.HasPrefix(line, "|"):
			cells := strings.Split(line, "|")
			if len(cells) < 3 {
				continue
			}
			for _, m := range eventCell.FindAllStringSubmatch(cells[1], -1) {
				types = append(types, m[1])
			}
		case inTable:
			inTable = false
		}
	}
	return types
}

func eventTableProblems(listed, known []string) []string {
	var problems []string
	for _, ty := range known {
		if !slices.Contains(listed, ty) {
			problems = append(problems, "the event table in skills/tuios/events.md does not list "+ty+": add a row that says when it fires")
		}
	}
	for _, ty := range listed {
		if !slices.Contains(known, ty) {
			problems = append(problems, "the event table in skills/tuios/events.md lists "+ty+", which subscribe refuses: remove it or fix the name")
		}
	}
	return problems
}

// TestSkillEventTableListsEveryType holds the event table of the agent skill
// to EventTypeNames, the types subscribe accepts. An agent that subscribes to
// a type from the table gets invalid_params when the name is wrong, and never
// learns of a type the table leaves out.
//
// It fails on a missing or unknown type; see TestEventTableLintCatchesEachForm.
func TestSkillEventTableListsEveryType(t *testing.T) {
	text, err := skills.Lookup("events")
	if err != nil {
		t.Fatal(err)
	}
	listed := eventTableTypes(text)
	if len(listed) < 30 {
		t.Fatalf("found %d types in the event table of skills/tuios/events.md, want the whole table", len(listed))
	}
	for _, p := range eventTableProblems(listed, append(slices.Clone(EventTypeNames), "gap")) {
		t.Error(p)
	}
}

// TestEventTableLintCatchesEachForm is the negative control of the event table
// lint: a type the table leaves out and a type subscribe does not know.
func TestEventTableLintCatchesEachForm(t *testing.T) {
	text := "| Type | When |\n| --- | --- |\n| `window-created`, `window-gone` | A pane opens |\n| `gap` | Lost |\n\nAfter the table: `window-closed`.\n"
	listed := eventTableTypes(text)
	if !slices.Equal(listed, []string{"window-created", "window-gone", "gap"}) {
		t.Fatalf("eventTableTypes = %v", listed)
	}
	got := eventTableProblems(listed, []string{"window-created", "window-closed", "gap"})
	want := []string{
		"the event table in skills/tuios/events.md does not list window-closed: add a row that says when it fires",
		"the event table in skills/tuios/events.md lists window-gone, which subscribe refuses: remove it or fix the name",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the lint found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
