package phone

import (
	"regexp"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// foundPlace is a line that a search found.
type foundPlace struct{ line, text string }

type foundFile struct {
	name   string
	places []foundPlace
}

var foundLine = regexp.MustCompile(`^(.+?):(\d+)(?::(.*))?$`)

// places are the results of a search, by file.
func places(text string) []foundFile {
	var out []foundFile
	for l := range strings.Lines(text) {
		if l = strings.TrimRight(l, "\r\n"); strings.TrimSpace(l) == "" {
			continue
		}
		name, at := l, foundPlace{}
		if m := foundLine.FindStringSubmatch(l); m != nil {
			name, at = m[1], foundPlace{m[2], strings.TrimSpace(m[3])}
		}
		if n := len(out); n == 0 || out[n-1].name != name {
			out = append(out, foundFile{name: name})
		}
		if at.line != "" {
			f := &out[len(out)-1]
			f.places = append(f.places, at)
		}
	}
	return out
}

// foundLines shows found places, at most most lines, and returns how many files
// it shows.
func foundLines(found []foundFile, target string, most int) int {
	lines := 0
	for i, f := range found {
		if lines+1+min(1, len(f.places)) > most {
			return i
		}
		codeLine(f.name, tone.Text)
		lines++
		for _, p := range f.places {
			if lines >= most {
				break
			}
			lines++
			showPlace(p, target)
		}
	}
	return len(found)
}

func showPlace(p foundPlace, target string) {
	ui.RichText(func() {
		ui.Text(strings.Repeat(" ", max(0, 5-len(p.line))) + p.line + "  ").Style(s.TextColor(tone.Text3))
		rest := strings.ReplaceAll(p.text, "\t", "    ")
		before, after, ok := strings.Cut(rest, target)
		if !ok || target == "" {
			ui.Text(rest)
			return
		}
		ui.Text(before)
		ui.Text(target).Style(s.TextColor(tone.Text), s.FontWeight(700))
		ui.Text(after)
	}).Style(monoFace(fontCode), s.TextColor(tone.Text2), s.NoWrap(true), s.PaddingX(16))
}
