package bench

// Verbatim copies of the width and cut functions tuios has today, taken from
// origin/main ecc82a24f, so the benchmarks and the difference table run them
// on the same inputs as tuios.dev/cellstr. Only the names changed.

import (
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

// internal/app/render_helpers.go

func appTruncateMeasured(line string, width int) (string, int) {
	if width <= 0 {
		return "", 0
	}
	out := appKeepCells(line, width)
	got := ansi.StringWidth(out)
	for target := width; got > width && target > 0; {
		target--
		out = appKeepCells(line, target)
		got = ansi.StringWidth(out)
	}
	return out, got
}

func appKeepCells(line string, n int) string {
	if ansi.StringWidth(line) <= n {
		return line
	}
	var b strings.Builder
	b.Grow(len(line))
	pos, seq := 0, 0
	cut := false
	pstate := parser.GroundState
	i := 0
	for i < len(line) {
		c := line[i]
		state, action := parser.Table.Transition(pstate, c)
		if action != parser.PrintAction && state != parser.Utf8State {
			if pstate == parser.GroundState {
				seq = i
			}
			pstate = state
			i++
			if state == parser.GroundState && (!cut || action != parser.ExecuteAction) {
				b.WriteString(line[seq:i])
			}
			continue
		}
		var size, width int
		if c < 0x80 && (i+1 == len(line) || line[i+1] < 0x80) {
			size, width = 1, 1
		} else {
			cluster, w := ansi.FirstGraphemeCluster(line[i:], ansi.GraphemeWidth)
			size, width = max(len(cluster), 1), w
		}
		if !cut && pos+width <= n {
			if pstate != parser.GroundState {
				b.WriteString(line[seq:i])
			}
			b.WriteString(line[i : i+size])
			pos += width
		} else {
			cut = true
		}
		pstate = parser.GroundState
		i += size
	}
	if pstate != parser.GroundState {
		b.WriteString(line[seq:])
	}
	return b.String()
}

// internal/app/linewidth.go

func appLineWidth(line string) int {
	w := 0
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c >= 0x80:
			return ansi.StringWidth(line)
		case c == 0x1b:
			if i+1 >= len(line) {
				return ansi.StringWidth(line)
			}
			switch line[i+1] {
			case '[':
				j := i + 2
				for j < len(line) && line[j] >= 0x30 && line[j] <= 0x3f {
					j++
				}
				if j >= len(line) || line[j] < 0x40 || line[j] > 0x7e {
					return ansi.StringWidth(line)
				}
				i = j
			default:
				return ansi.StringWidth(line)
			}
		case c < 0x20 || c == 0x7f:
		default:
			w++
		}
	}
	return w
}

// internal/overlay/controls.go (chromekit.Ellipsis is "…" by default)

func overlayTruncate(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	ell := "…"
	if lipgloss.Width(ell) >= maxWidth {
		ell = ""
	}
	target := max(maxWidth-lipgloss.Width(ell), 0)
	runes := []rune(s)
	fits, over := 0, len(runes)+1
	for over-fits > 1 {
		mid := fits + (over-fits)/2
		if lipgloss.Width(string(runes[:mid])) <= target {
			fits = mid
		} else {
			over = mid
		}
	}
	return string(runes[:fits]) + ell
}

// loom/canvas.go

func loomNextGrapheme(s *string) (string, int) {
	if t := *s; t != "" && t[0] >= 0x20 && t[0] < 0x7f && (len(t) == 1 || t[1] < 0x80) {
		*s = t[1:]
		return t[:1], 1
	}
	g, w := ansi.FirstGraphemeCluster(*s, ansi.GraphemeWidth)
	if g == "" {
		_, size := utf8.DecodeRuneInString(*s)
		*s = (*s)[max(size, 1):]
		return "", 0
	}
	*s = (*s)[len(g):]
	r, _ := utf8.DecodeRuneInString(g)
	switch {
	case r == utf8.RuneError && !utf8.ValidString(g):
		return "�", 1
	case r < 0x20 || (r >= 0x7f && r < 0xa0):
		return "", 0
	case w > 2:
		w = 2
	}
	return g, w
}

func loomWidth(s string) int {
	n := 0
	for s != "" {
		_, w := loomNextGrapheme(&s)
		n += w
	}
	return n
}

func loomTruncate(s string, n int, tail string) string {
	if n <= 0 {
		return ""
	}
	if loomWidth(s) <= n {
		return s
	}
	tw := loomWidth(tail)
	if tw > n {
		tail, tw = "", 0
	}
	var b strings.Builder
	used := 0
	for s != "" {
		g, w := loomNextGrapheme(&s)
		if w == 0 {
			continue
		}
		if used+w > n-tw {
			break
		}
		b.WriteString(g)
		used += w
	}
	return b.String() + tail
}

// plot/grid.go

func plotWidth(s string) int {
	n := 0
	for s != "" {
		cl, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		s = s[len(cl):]
		if w > 0 && !plotIsControl(cl) {
			n += w
		}
	}
	return n
}

func plotTruncate(s string, n int, tail string) string {
	if plotWidth(s) <= n {
		return s
	}
	tw := plotWidth(tail)
	if n < tw {
		return ""
	}
	var b strings.Builder
	used := 0
	for s != "" {
		cl, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		s = s[len(cl):]
		if w <= 0 || plotIsControl(cl) {
			continue
		}
		if used+w > n-tw {
			break
		}
		b.WriteString(cl)
		used += w
	}
	return b.String() + tail
}

func plotIsControl(cl string) bool {
	if cl == "" {
		return true
	}
	r := []rune(cl)[0]
	return r < 0x20 || (r >= 0x7f && r < 0xa0)
}

// internal/session/shell_commands.go

func sessionTruncateCells(line string, n int) string {
	i := 0
	for pos := range line {
		if i == n {
			return line[:pos]
		}
		i++
	}
	return line
}

// internal/app/scratch.go

func appTruncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:max(n, 0)])
}

// internal/webshell/programs.go

func webshellEllipsize(s string, w int) string {
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w <= 0 {
		return ""
	}
	return string(r[:w-1]) + "…"
}
