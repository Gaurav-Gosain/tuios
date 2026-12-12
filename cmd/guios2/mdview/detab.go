package mdview

import "strings"

func detabFences(src string) string {
	if !strings.Contains(src, "\t") {
		return src
	}
	lines := strings.SplitAfter(src, "\n")
	fence := ""
	for i, ln := range lines {
		t := strings.TrimLeft(ln, " ")
		if fence == "" {
			if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
				fence = t[:3]
			}
			continue
		}
		if strings.HasPrefix(t, fence) {
			fence = ""
			continue
		}
		if strings.Contains(ln, "\t") {
			lines[i] = expandTabs(ln, 4)
		}
	}
	return strings.Join(lines, "")
}

func expandTabs(s string, width int) string {
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := width - col%width
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}
