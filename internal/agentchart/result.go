package agentchart

import (
	"strconv"
	"strings"
	"time"
)

var resultHeads = [...]struct{ label, form string }{
	{"bar chart", Bars},
	{"share bar", Share},
	{"line chart", Summary},
	{"column chart", Summary},
	{"sparklines", Summary},
}

func resultHead(text string) (form, title string, ok bool) {
	head, _, _ := strings.Cut(text, "\n")
	if !strings.Contains(head, " · from ") {
		return "", "", false
	}
	for _, h := range resultHeads {
		rest, found := strings.CutPrefix(head, h.label)
		if !found {
			continue
		}
		if quoted, has := strings.CutPrefix(rest, " \""); has {
			end := strings.LastIndex(quoted, "\" · ")
			return h.form, quoted[:max(end, 0)], end >= 0
		}
		return h.form, "", strings.HasPrefix(rest, " · ")
	}
	return "", "", false
}

// IsResult reports whether the text of a tool result says that a chart was
// drawn. It is a cheap check of the first line.
func IsResult(text string) bool {
	_, _, ok := resultHead(text)
	return ok
}

// FromResult reads the words in which the tool says what it drew: a value for
// each bar or part, and the lowest, last and highest value of each series
// over time. It is nil when they cannot be read in full. clean is as for
// FromCall.
func FromResult(text string, clean func(string) string) *Chart {
	form, title, ok := resultHead(text)
	if !ok || len(text) > MaxBytes {
		return nil
	}
	c := &Chart{Form: form, Title: tidy(title, nameMax, clean), Series: []Series{{}}}
	if form == Summary {
		c.Series = []Series{{Name: "min"}, {Name: "last"}, {Name: "max"}}
	}
	first := unread
	for _, line := range strings.Split(text, "\n")[1:] {
		row, is := strings.CutPrefix(line, "- ")
		if !is {
			if strings.HasPrefix(line, "and ") || strings.HasPrefix(line, "note: ") && !strings.Contains(line, "in a terminal") {
				c.Notes = append(c.Notes[:min(len(c.Notes), maxNotes)], tidy(line, noteMax, clean))
			}
			continue
		}
		at := strings.LastIndex(row, ": ")
		if at < 0 {
			return nil
		}
		c.X = append(c.X, tidy(row[:at], nameMax, clean))
		facts := strings.Split(row[at+2:], " · ")
		for i := range c.Series {
			s := &c.Series[i]
			val := facts[0]
			for _, f := range facts {
				if rest, is := strings.CutPrefix(f, s.Name+" "); is {
					val, _, _ = strings.Cut(rest, " at ")
				}
			}
			v, ok := c.read(val, &first)
			if !ok {
				return nil
			}
			s.Values = append(s.Values, &v)
		}
	}
	c.Unit = tidy(c.Unit, 12, clean)
	if !c.OK() {
		return nil
	}
	return c
}

// Table is the chart as a table in text, with a tab between the columns.
func (c *Chart) Table() string {
	var b strings.Builder
	b.WriteString("name")
	for _, s := range c.Series {
		b.WriteByte('\t')
		b.WriteString(s.Name)
	}
	for i, x := range c.X {
		if c.At != nil {
			x = strings.TrimSuffix(time.UnixMilli(c.At[i]).UTC().Format(time.DateTime), " 00:00:00")
		}
		b.WriteByte('\n')
		b.WriteString(x)
		for _, s := range c.Series {
			b.WriteByte('\t')
			if v := s.Values[i]; v != nil {
				b.WriteString(strconv.FormatFloat(*v, 'f', -1, 64))
			}
		}
	}
	return b.String()
}
