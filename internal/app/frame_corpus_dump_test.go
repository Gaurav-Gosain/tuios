package app

import (
	"fmt"
	"strings"
)

func dumpFrame(c *frameCanvas) string {
	var b strings.Builder
	for y, line := range c.testLines() {
		var text strings.Builder
		var runs []string
		prev, start := "", 0
		for x := range line {
			cl := &line[x]
			key := "cont"
			if cl.Width > 0 {
				text.WriteString(cl.Content)
				s := &cl.Style
				key = fmt.Sprintf("w%d fg=%s bg=%s ul=%s a=%d u=%d link=%q", cl.Width,
					corpusColor(s.Fg), corpusColor(s.Bg), corpusColor(s.UnderlineColor), s.Attrs, s.Underline, cl.Link.URL)
			}
			if x > 0 && key != prev {
				runs = append(runs, fmt.Sprintf("  %d-%d %s", start, x-1, prev))
				start = x
			}
			prev = key
		}
		runs = append(runs, fmt.Sprintf("  %d-%d %s", start, len(line)-1, prev))
		fmt.Fprintf(&b, "%02d|%s\n", y, strings.TrimRight(text.String(), " "))
		for _, r := range runs {
			b.WriteString(r)
			b.WriteByte('\n')
		}
	}
	return b.String()
}
