// Package agentchart reads a chart that an agent asked for into a plain value
// that any client can draw: the form, the names, the points and the unit.
//
// Today it knows one source, the chart tool of the easel mod of Claude Code.
// The call holds the table, or leaves it out and means the tool result before
// it. The result says in words what was drawn. FromCall reads the call,
// FromResult reads those words, and Pick chooses between the two.
//
// The data comes from an agent, so the package is strict. A cell that is not a
// number is counted in Skipped and never guessed. A call that leaves a choice
// open gives no chart, and the client then shows the text of the result.
// Every string is cleaned and cut, and every count has a limit.
package agentchart

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Forms of a chart.
const (
	Line    = "line"
	Columns = "columns"
	Bars    = "bars"
	Sparks  = "sparks"
	Share   = "share"
	// Summary is a chart over time of which only the lowest, the last and the
	// highest value of each series are known: the call had no data. X holds
	// the names, and the three series are min, last and max.
	Summary = "summary"
)

// Limits on what one chart holds. A call past them gives no chart, and the
// words of the result are read in its place.
const (
	MaxBytes  = 64 << 10
	MaxPoints = 4096
	MaxMarks  = 12
	maxCells  = 1 << 16
	maxTime   = 4e14
	maxValue  = 1e300
	maxNotes  = 3
	nameMax   = 80
	noteMax   = 240
)

// Chart is a chart as plain values.
type Chart struct {
	Form  string `json:"form"`
	Title string `json:"title,omitempty"`
	Unit  string `json:"unit,omitempty"`
	// X names the points: a category each, or a time each.
	X []string `json:"x"`
	// At is the time of each X in Unix milliseconds, when all of them are
	// times. The points are then in the order of time.
	At     []int64  `json:"at,omitempty"`
	Series []Series `json:"series"`
	Marks  []Mark   `json:"marks,omitempty"`
	// Log asks for a log scale.
	Log bool `json:"log,omitzero"`
	// Stacked says that the values of the series at one X add up, so columns
	// stand on each other.
	Stacked bool `json:"stacked,omitzero"`
	// Skipped counts the cells that hold no number.
	Skipped int `json:"skipped,omitzero"`
	// Notes are sentences of the tool about what it left out.
	Notes []string `json:"notes,omitempty"`
}

// Series is one line or one color of bars. It has a value for each X, and nil
// where there is none.
type Series struct {
	Name   string     `json:"name,omitempty"`
	Values []*float64 `json:"values"`
	counts []float64
}

// Mark is an event at a time.
type Mark struct {
	At    int64  `json:"at"`
	Label string `json:"label,omitempty"`
}

// IsCall reports whether a tool draws a chart that this package reads.
func IsCall(tool string) bool {
	return strings.HasPrefix(tool, "mcp__") && strings.HasSuffix(tool, "easel__chart")
}

func named(form string) bool { return form == Bars || form == Share }

// Pick is the chart to show for a call and its result, nil for none. result is
// nil when the tool drew nothing, or did not answer yet. The table of the call
// wins, because the result has only words. The result wins where the two do
// not agree on the form.
func Pick(call, result *Chart) *Chart {
	if result != nil && call != nil && (call.Form == result.Form || result.Form == Summary && !named(call.Form)) {
		return call
	}
	return result
}

// OK reports whether the parts of a chart agree with each other. A client that
// gets a chart from another machine checks it before it draws it.
func (c *Chart) OK() bool {
	timed, share := len(c.At) > 0, c.Form == Share
	if len(c.X) == 0 || len(c.Series) == 0 || len(c.X)*len(c.Series) > MaxPoints || timed && len(c.At) != len(c.X) ||
		share && len(c.Series) > 1 {
		return false
	}
	for i, ms := range c.At {
		if ms < -maxTime || ms > maxTime || i > 0 && ms < c.At[i-1] {
			return false
		}
	}
	for _, m := range c.Marks {
		if !timed || m.At < c.At[0] || m.At > c.At[len(c.At)-1] {
			return false
		}
	}
	for _, s := range c.Series {
		if len(s.Values) != len(c.X) {
			return false
		}
		n, sum := 0, 0.0
		for _, v := range s.Values {
			if v != nil && (*v > maxValue || *v < -maxValue || c.Log && *v <= 0 || share && *v < 0) {
				return false
			}
			if v != nil {
				n++
				sum += *v
			}
		}
		if n == 0 || share && sum == 0 {
			return false
		}
	}
	return true
}

type request struct {
	Data    json.RawMessage `json:"data"`
	X       string          `json:"x"`
	Y       []string        `json:"y"`
	By      []string        `json:"by"`
	Form    string          `json:"form"`
	Combine string          `json:"combine"`
	Top     int             `json:"top"`
	Unit    string          `json:"unit"`
	Zone    string          `json:"zone"`
	Log     bool            `json:"log"`
	Title   string          `json:"title"`
	Marks   []struct {
		At    string `json:"at"`
		Label string `json:"label"`
	} `json:"marks"`
}

// FromCall reads the arguments of a call. It is nil when the call has no table
// of its own, or one that cannot be read without a guess. clean is applied to
// every string that is kept, and may be nil.
func FromCall(input []byte, clean func(string) string) *Chart {
	var q request
	if len(input) > 2*MaxBytes || jsonx.Unmarshal(input, &q) != nil || !slices.Contains(forms, q.Form) {
		return nil
	}
	t := readTable(q.Data)
	if t == nil || !t.cast(&q) {
		return nil
	}
	c := t.chart(&q)
	if c == nil || !c.OK() || q.Top > 0 && (named(c.Form) && q.Top < len(c.X) || !named(c.Form) && q.Top < len(c.Series)) {
		return nil
	}
	c.Title, c.Unit = tidy(q.Title, nameMax, clean), tidy(c.Unit, 12, clean)
	for i := range c.X {
		c.X[i] = tidy(c.X[i], nameMax, clean)
	}
	for i := range c.Series {
		c.Series[i].Name = tidy(c.Series[i].Name, nameMax, clean)
	}
	for i := range c.Marks {
		c.Marks[i].Label = tidy(c.Marks[i].Label, nameMax, clean)
	}
	return c
}

var forms = []string{"", Line, Columns, Bars, Sparks, Share}

func index(m map[string]int, key string) (i int, added bool) {
	i, ok := m[key]
	if !ok {
		i = len(m)
		m[key] = i
	}
	return i, !ok
}

func (t *table) chart(q *request) *Chart {
	c := &Chart{Form: q.Form, Unit: q.Unit}
	local, timed := q.Zone == "local", false
	if !named(c.Form) {
		timed = t.times(local)
	}
	if c.Form == "" {
		c.Form = Bars
		if timed {
			c.Form = Line
		}
	}
	c.Log = q.Log && c.Form == Line
	xs, names := map[string]int{}, map[string]int{}
	first := unread
	for _, r := range t.rows {
		x := r.cells[t.x]
		if timed {
			x = strconv.FormatInt(r.at, 10)
		}
		xi, added := index(xs, x)
		if added {
			c.X = append(c.X, x)
			if timed {
				c.At = append(c.At, r.at)
			}
		}
		for _, y := range t.y {
			name := t.seriesName(r.cells, y)
			si, added := index(names, name)
			if added {
				if len(names)*len(t.rows) > maxCells {
					return nil
				}
				c.Series = append(c.Series, Series{Name: name, Values: make([]*float64, len(t.rows)), counts: make([]float64, len(t.rows))})
			}
			if r.cells[y] == "" {
				continue
			}
			v, ok := c.read(r.cells[y], &first)
			if !ok || c.Log && v <= 0 {
				c.Skipped++
				continue
			}
			vals := c.Series[si].Values
			switch p := vals[xi]; {
			case p == nil:
				vals[xi] = &v
			case q.Combine == "":
				return nil
			case q.Combine == "max":
				*p = max(*p, v)
			case q.Combine == "min":
				*p = min(*p, v)
			default:
				*p += v
			}
			c.Series[si].counts[xi]++
		}
	}
	for i := range c.Series {
		s := &c.Series[i]
		s.Values = s.Values[:len(c.X)]
		for k, v := range s.Values {
			if v != nil && q.Combine == "mean" {
				*v /= s.counts[k]
			}
		}
	}
	c.Stacked = c.Form == Columns && q.Combine == "sum" && len(c.Series) > 1
	if timed {
		c.X = timeLabels(c.At)
	} else if !named(c.Form) {
		c.Notes = []string{"The times cannot be read. The points are in the order of the rows."}
	}
	for _, m := range q.Marks[:min(len(q.Marks), MaxMarks)] {
		if ms, ok := parseTime(m.At, local); ok && timed && ms >= c.At[0] && ms <= c.At[len(c.At)-1] {
			c.Marks = append(c.Marks, Mark{At: ms, Label: m.Label})
		}
	}
	return c
}

func tidy(s string, most int, clean func(string) string) string {
	if clean != nil {
		s = clean(s)
	}
	var b strings.Builder
	n := 0
	for i, word := range strings.Fields(s) {
		if i > 0 {
			word = " " + word
		}
		for _, r := range word {
			if r == unicode.ReplacementChar || !unicode.IsGraphic(r) {
				continue
			}
			if n++; n > most {
				return b.String() + "…"
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}
