package harness

import (
	"slices"
	"strconv"
	"strings"
)

// WaitsOn is one [[screen.waits_on]] entry: a pattern whose first group is a
// count, the region it reads, and what it counts in the singular.
//
// With Rows, the pattern finds a list and its first group is the lines of it.
// Each line that Rows matches counts as one, or as the number in the first
// group of Rows when that group matched, as in "5 more".
//
// An entry whose What an entry before it counted is not read, so a list can
// stand in for a footer that a narrow pane cuts.
type WaitsOn struct {
	Region string `toml:"region"`
	Regex  string `toml:"regex"`
	Rows   string `toml:"rows"`
	What   string `toml:"what"`

	re   *compiledRegex
	rows *compiledRegex
}

const maxWaitsOn = 8

func checkWaitsOn(list []WaitsOn) error {
	if len(list) > maxWaitsOn {
		return errorf("%d waits_on entries, limit %d", len(list), maxWaitsOn)
	}
	for i := range list {
		w := &list[i]
		region, _, err := normalizeScreenRegion(w.Region)
		if err != nil {
			return errorf("waits_on %d: %w", i, err)
		}
		w.Region = region
		re, err := compileOnePattern(w.Regex)
		if err != nil {
			return errorf("waits_on %d: pattern %q: %w", i, w.Regex, err)
		}
		if re.subexp < 1 || w.What == "" {
			return errorf("waits_on %d: the pattern needs a group for the count, and what names the thing counted", i)
		}
		w.re = re
		if w.Rows == "" {
			continue
		}
		if w.rows, err = compileOnePattern(w.Rows); err != nil {
			return errorf("waits_on %d: rows %q: %w", i, w.Rows, err)
		}
		if w.rows.subexp < 1 {
			return errorf("waits_on %d: rows needs a group for the count a line can hold", i)
		}
	}
	return nil
}

func (w *WaitsOn) count(lines []string) int {
	if w.rows == nil {
		for _, line := range lines {
			if !w.re.mayMatch(line) {
				continue
			}
			if sub := w.re.regexp().FindStringSubmatch(line); len(sub) > 1 {
				if n, err := strconv.Atoi(sub[1]); err == nil && n > 0 {
					return n
				}
			}
		}
		return 0
	}
	joined := strings.Join(lines, "\n")
	if !w.re.mayMatch(joined) {
		return 0
	}
	sub := w.re.regexp().FindStringSubmatch(joined)
	if len(sub) < 2 {
		return 0
	}
	total := 0
	rowsRe := w.rows.regexp()
	for line := range strings.Lines(sub[1]) {
		row := rowsRe.FindStringSubmatch(strings.TrimRight(line, "\n"))
		switch {
		case len(row) < 2:
		case row[1] == "":
			total++
		default:
			if n, err := strconv.Atoi(row[1]); err == nil && n > 0 {
				total += n
			}
		}
	}
	return total
}

// WaitsOn is what the screen tail of harness id says the agent still waits
// on, such as "1 background shell", or "" when it says nothing. Each entry
// that matches adds its count, in the order the manifest lists them.
func (r *Registry) WaitsOn(id string, tail []string) string {
	m := r.Lookup(id)
	if m == nil || !m.Screen.Enabled || len(m.Screen.WaitsOn) == 0 {
		return ""
	}
	out := ""
	var counted []string
	for i := range m.Screen.WaitsOn {
		w := &m.Screen.WaitsOn[i]
		if w.re == nil || slices.Contains(counted, w.What) {
			continue
		}
		n := w.count(regionLines(tail, w.Region))
		if n == 0 {
			continue
		}
		counted = append(counted, w.What)
		what := w.What
		if n != 1 {
			what += "s"
		}
		if out != "" {
			out += ", "
		}
		out += strconv.Itoa(n) + " " + what
	}
	return out
}
