package editor

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

type step struct {
	kind         string
	src          string
	key          string
	label, value string
	at           string
	by           float64
	text         string
}

const quotedText = `'((?:[^'\\]|\\.)*)'`

type stepFormEntry struct {
	kind string
	form *regexp.Regexp
}

var (
	stepFormsOnce sync.Once
	stepFormsVal  []stepFormEntry
)

func stepForms() []stepFormEntry {
	stepFormsOnce.Do(func() {
		stepFormsVal = []stepFormEntry{
			{"add", regexp.MustCompile(`^tally\('state\.(\w+)', ` + quotedText + `, ` + quotedText + `, (-?\d+(?:\.\d+)?)(?:, ` + quotedText + `)?\)$`)},
			{"count", regexp.MustCompile(`^set\('state\.(\w+)', state\.(\w+) ([+-]) (\d+(?:\.\d+)?)\)$`)},
			{"put", regexp.MustCompile(`^set\('state\.(\w+)', ` + quotedText + `\)$`)},
			{"say", regexp.MustCompile(`^say\(` + quotedText + `\)$`)},
			{"fresh", regexp.MustCompile(`^refresh\('state\.(\w+)'\)$`)},
			{"web", regexp.MustCompile(`^open\('(https://[^'\\]+)'\)$`)},
			{"take", regexp.MustCompile(`^remove\('state\.(\w+)', ` + quotedText + `\)$`)},
			{"run", regexp.MustCompile(`^run\('state\.(\w+)', ` + quotedText + `\)$`)},
			{"close", regexp.MustCompile(`^close\(\)$`)},
		}
	})
	return stepFormsVal
}

var escaped = lazyRE(`\\(.)`)

func unquote(s string) string { return escaped().ReplaceAllString(s, "$1") }

func inQuotes(s string) string {
	return "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(s) + "'"
}

func stepOf(src string) step {
	for _, f := range stepForms() {
		m := f.form.FindStringSubmatch(src)
		if m == nil {
			continue
		}
		s := step{kind: f.kind, src: src}
		switch f.kind {
		case "add":
			s.key, s.label, s.value, s.at = m[1], unquote(m[2]), unquote(m[3]), unquote(m[5])
			s.by, _ = strconv.ParseFloat(m[4], 64)
		case "count":
			if m[1] != m[2] {
				continue
			}
			s.key = m[1]
			s.by, _ = strconv.ParseFloat(m[3]+m[4], 64)
		case "put", "run":
			s.key, s.text = m[1], unquote(m[2])
		case "fresh":
			s.key = m[1]
		case "say", "web":
			s.text = unquote(m[1])
		}
		return s
	}
	return step{kind: "other", src: src}
}

func (s step) String() string {
	at := inQuotes("state." + s.key)
	switch s.kind {
	case "add":
		tail := ""
		if s.at != "" {
			tail = ", " + inQuotes(s.at)
		}
		return "tally(" + at + ", " + inQuotes(s.label) + ", " + inQuotes(s.value) + ", " + number(s.by) + tail + ")"
	case "count":
		sign, by := " + ", s.by
		if by < 0 {
			sign, by = " - ", -by
		}
		return "set(" + at + ", state." + s.key + sign + number(by) + ")"
	case "put":
		return "set(" + at + ", " + inQuotes(s.text) + ")"
	case "say":
		return "say(" + inQuotes(s.text) + ")"
	case "fresh":
		return "refresh(" + at + ")"
	case "web":
		return "open(" + inQuotes(s.text) + ")"
	case "run":
		return "run(" + at + ", " + inQuotes(s.text) + ")"
	case "close":
		return "close()"
	}
	return s.src
}

func stepsOf(n *tml.Node) []step {
	src := n.AttrString("on-press")
	acts, err := tml.ParseActions(src)
	if err != nil {
		return nil
	}
	var out []step
	for i, a := range acts {
		end := len(src)
		if i+1 < len(acts) {
			end = acts[i+1].Off
		}
		out = append(out, stepOf(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(src[a.Off:end]), ";"))))
	}
	return out
}

func setSteps(d *edit.Doc, ptr string, list []step) error {
	if len(list) == 0 {
		return d.Unset(ptr, "on-press")
	}
	s := make([]string, len(list))
	for i := range list {
		s[i] = list[i].String()
	}
	return d.Set(ptr, "on-press", strings.Join(s, "; "))
}

type goal struct {
	ptr, in      string
	name, role   string
	kind         string
	key          string
	label, value string
	rows         []record
	file         string
}

var (
	counterForm = lazyRE(`^([^{}]*)\{state\.([A-Za-z_]\w*)\}([^{}]*)$`)
	numberForm  = lazyRE(`^(\D*?)(-?\d[\d,]*(?:\.\d+)?)(\D*)$`)
)

func counterIn(v string) (key, before, after string, ok bool) {
	m := counterForm().FindStringSubmatch(v)
	if m == nil {
		return "", "", "", false
	}
	return m[2], m[1], m[3], true
}

func numberIn(v string) (before string, n json.RawMessage, after string, ok bool) {
	m := numberForm().FindStringSubmatch(v)
	if m == nil {
		return "", nil, "", false
	}
	n = json.RawMessage(strings.ReplaceAll(m[2], ",", ""))
	return m[1], n, m[3], isNumber(n)
}

func (g goal) step(by float64) step {
	if g.kind != "rows" {
		return step{kind: "count", key: g.key, by: by}
	}
	s := step{kind: "add", key: g.key, label: g.label, value: g.value, by: by}
	if _, _, ok := g.now(time.Now()); !ok && len(g.rows) > 0 {
		s.at = shown(g.rows[0].at(g.label))
	}
	return s
}

func (g goal) names() []string {
	out := make([]string, len(g.rows))
	for i := range g.rows {
		out[i] = shown(g.rows[i].at(g.label))
	}
	return out
}

func (g goal) now(t time.Time) (label, unit string, ok bool) { return tml.NowLabel(g.names(), t) }

func goalOf(root *tml.Node, ptr string) (goal, bool) {
	n := root.At(ptr)
	if n == nil || n.IsText() {
		return goal{}, false
	}
	g := goal{in: ptr, role: n.AttrString("role")}
	g.name, g.ptr = partName(root, ptr)
	if g.role == "" {
		g.role = root.At(g.ptr).AttrString("role")
	}
	switch n.Type {
	case "stat", "gauge", "progress":
		v := n.AttrString("value")
		if key, _, _, ok := counterIn(v); ok {
			g.kind, g.key = "number", key
			return g, isNumber(stateOf(root).vals[key])
		}
		_, _, _, ok := numberIn(v)
		g.kind = "number"
		return g, ok && !isLive(v)
	}
	list, ok := rowsIn(root, n)
	if !ok || n.Type == "list" {
		return goal{}, false
	}
	g.kind, g.rows, g.key = "rows", list, stateKey(n.AttrString(rowsAttr(n)))
	if _, feed := feedOfPart(root, n); feed != nil {
		g.file = feedName(feed)
	}
	cols := columnsOf(n, list)
	for _, c := range cols {
		switch {
		case c.key == "":
		case g.label == "":
			g.label = c.key
		case g.value == "" && c.number:
			g.value = c.key
		}
	}
	return g, g.label != "" && g.value != ""
}

func goalsOf(root *tml.Node) []goal {
	var out []goal
	root.Walk(func(n *tml.Node, ptr string) bool {
		if g, ok := goalOf(root, ptr); ok {
			out = append(out, g)
		}
		return true
	})
	return out
}

func goalFor(list []goal, s step) (goal, bool) {
	kind := "number"
	if s.kind == "add" {
		kind = "rows"
	}
	for _, g := range list {
		if g.key != "" && g.key == s.key && g.kind == kind {
			return g, true
		}
	}
	return goal{}, false
}

func (g *goal) ready(d *edit.Doc) error {
	if g.key != "" {
		return nil
	}
	if g.kind == "rows" {
		key, err := shareRows(d, g.in, g.name)
		g.key = key
		return err
	}
	before, n, after, ok := numberIn(d.Root().At(g.in).AttrString("value"))
	if !ok {
		return edit.ErrNoPart
	}
	g.key = slug(d.Root(), g.name)
	if err := addState(d, g.key, n); err != nil {
		return err
	}
	return d.Set(g.in, "value", before+"{state."+g.key+"}"+after)
}

func addState(d *edit.Doc, key string, v json.RawMessage) error {
	st := stateOf(d.Root())
	if st.vals[key] == nil {
		st.keys = append(st.keys, key)
	}
	st.vals[key] = v
	return setState(d, st)
}

func settleButtons(d *edit.Doc) error {
	goals := goalsOf(d.Root())
	var at []string
	d.Root().Walk(func(n *tml.Node, ptr string) bool {
		if n.AttrString("on-press") != "" {
			at = append(at, ptr)
		}
		return true
	})
	for _, ptr := range at {
		was := stepsOf(d.Root().At(ptr))
		var now []step
		var lost []string
		for _, s := range was {
			if s.kind != "add" && s.kind != "count" {
				now = append(now, s)
				continue
			}
			g, ok := goalFor(goals, s)
			if !ok {
				lost = append(lost, s.key)
				continue
			}
			if s.kind == "add" {
				if _, _, times := g.now(time.Now()); !times && s.at == "" || g.label != s.label {
					s.at = g.step(1).at
				}
				s.label, s.value = g.label, g.value
			}
			now = append(now, s)
		}
		if slices.Equal(was, now) {
			continue
		}
		if err := setSteps(d, ptr, now); err != nil {
			return err
		}
		if err := forgetState(d, lost); err != nil {
			return err
		}
	}
	return nil
}

func counts(root *tml.Node, key string) bool {
	found := false
	root.Walk(func(n *tml.Node, _ string) bool {
		if n.AttrString("on-press") != "" && !found {
			for _, s := range stepsOf(n) {
				if s.kind == "count" && s.key == key {
					found = true
					break
				}
			}
		}
		return !found
	})
	return found
}

func forgetState(d *edit.Doc, keys []string) error {
	st, gone := stateOf(d.Root()), false
	for _, k := range keys {
		if st.vals[k] == nil || regexp.MustCompile(`state\.`+k+`\b`).Match(d.Source()) {
			continue
		}
		delete(st.vals, k)
		st.keys = slices.DeleteFunc(st.keys, func(s string) bool { return s == k })
		gone = true
	}
	if !gone {
		return nil
	}
	return setState(d, st)
}
