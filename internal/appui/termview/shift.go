package termview

import "strings"

// Text is the rows of the frame as plain text.
func (f Frame) Text() []string {
	out := make([]string, len(f.Lines))
	for i, l := range f.Lines {
		var b strings.Builder
		for _, r := range l.Runs {
			b.WriteString(r.Text)
		}
		out[i] = strings.TrimRight(b.String(), " ")
	}
	return out
}

// Shift is how many rows a program moved its text between two screens: down
// is positive, as when it shows earlier text. It looks only at the rows that
// changed, so a header, a status line or a prompt that stays does not count.
// It is 0 when no move explains most of the change.
func Shift(before, after []string) int {
	n := min(len(before), len(after))
	best, most := 0, 0
	for d := 1; d < n; d++ {
		for _, by := range [2]int{d, -d} {
			same, changed := 0, 0
			for y := range n {
				if after[y] == "" || after[y] == before[y] {
					continue
				}
				from := y - by
				if from < 0 || from >= n {
					continue
				}
				changed++
				if before[from] == after[y] {
					same++
				}
			}
			if same >= 3 && same*5 >= changed*3 && same > most {
				best, most = by, same
			}
		}
	}
	return best
}
