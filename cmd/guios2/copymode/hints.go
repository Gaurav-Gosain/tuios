package copymode

import (
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/hints"
)

// Hint actions: copy the text, type it into the pane, or open it.
const (
	HintCopy = iota
	HintType
	HintOpen
)

const (
	hintJoin   = 16
	hintStride = 1 << 24
)

type stretch struct{ y, x, n int }

type hint struct {
	at          []stretch
	text, label string
	scoped      bool
}

type labels struct {
	typed, letters string
	action         int
	here           bool
	panes          []*Mode
	ids            []string
	ver            *ui.Signal[int]
}

// HintPane is a pane that takes labels. The first of a set has the keys.
type HintPane struct {
	ID   string
	Mode *Mode
	// Top is the first row of the pane that shows.
	Top int
	// Row and Col are where the cursor of the program is.
	Row, Col int
	// Hidden reports whether something covers the cell at a row and a column
	// of what the pane shows. Nil covers none.
	Hidden func(row, col int) bool
}

// Label labels the links, paths, hashes and addresses that the panes show,
// with one set of labels. The text nearest the cursor of the first pane gets
// the shortest label. paths labels only paths and file links, to open them
// here. It reports false when there is nothing to label.
func Label(panes []HintPane, paths bool) bool {
	for _, p := range panes {
		p.Mode.top = p.Top
	}
	return label(panes, paths)
}

func label(panes []HintPane, paths bool) bool {
	type spot struct {
		pane int
		hint
	}
	var spots []spot
	var targets []hints.Target
	for rank, p := range panes {
		m := p.Mode
		for _, h := range m.targets() {
			if paths && !h.scoped || hiddenAt(p, h.at[0], 1) {
				continue
			}
			dy, dx := h.at[0].y-p.Row, h.at[0].x-p.Col
			t := hints.Target{Text: h.text, Distance: rank*hintStride + min(max(dy, -dy)*(m.cols+1)+max(dx, -dx), hintStride-1)}
			if h.scoped && len(panes) > 1 {
				t.Key = p.ID + "\x00" + h.text
			}
			spots, targets = append(spots, spot{rank, h}), append(targets, t)
		}
	}
	letters := panes[0].Mode.HintConfig.LabelAlphabet()
	for len(spots) > 0 {
		names, kept := hints.Assign(targets, letters), 0
		for i, h := range spots {
			if hiddenAt(panes[h.pane], h.at[0], len(names[i])) {
				continue
			}
			h.label = names[i]
			spots[kept], targets[kept] = h, targets[i]
			kept++
		}
		if kept == len(spots) {
			break
		}
		spots, targets = spots[:kept], targets[:kept]
	}
	if len(spots) == 0 {
		return false
	}
	on := &labels{letters: letters, here: paths, ver: ui.NewSignal(0)}
	for _, p := range panes {
		p.Mode.hints, p.Mode.on, p.Mode.message = []hint{}, on, ""
		on.panes, on.ids = append(on.panes, p.Mode), append(on.ids, p.ID)
	}
	for _, h := range spots {
		m := panes[h.pane].Mode
		m.hints = append(m.hints, h.hint)
	}
	panes[0].Mode.message = "Type a label to copy. Use Ctrl with the label to open."
	if paths {
		panes[0].Mode.message = "Type a label to open the path here."
	}
	return true
}

func hiddenAt(p HintPane, at stretch, n int) bool {
	if p.Hidden == nil {
		return false
	}
	for i := range n {
		if at.x+i < p.Mode.cols && p.Hidden(at.y-p.Top, at.x+i) {
			return true
		}
	}
	return false
}

// Hinting reports whether labels show on the pane.
func (m *Mode) Hinting() bool { return m.on != nil }

// Labels puts the labels of the pane in to, by the text each is on.
func (m *Mode) Labels(to map[string]string) {
	for _, h := range m.hints {
		to[h.text] = h.label
	}
}

func (m *Mode) targets() []hint {
	builtins, _ := hints.ParseBuiltins(m.HintConfig.Builtins)
	matcher, _ := hints.New(builtins, m.HintConfig.Patterns)
	var found []hint
	end := min(m.top+m.shown, len(m.rows))
	for y := m.top; y < end; {
		first, line := y, m.rows[y]
		for y++; y < end && m.wraps[y-1] && y-first < hintJoin; y++ {
			line = append(line[:len(line):len(line)], m.rows[y]...)
		}
		text := string(line)
		for _, r := range matcher.Find(text) {
			h := hint{text: text[r.Start:r.End]}
			h.scoped = r.Kind == hints.Path || r.Kind == hints.Diff ||
				r.Kind == hints.URL && strings.HasPrefix(strings.ToLower(h.text), "file:")
			from := utf8.RuneCountInString(text[:r.Start])
			to, row := from+utf8.RuneCountInString(h.text), first
			for from < to {
				n := len(m.rows[row])
				if from < n {
					h.at = append(h.at, stretch{y: row, x: from, n: min(to, n) - from})
				}
				from, to, row = max(from-n, 0), to-n, row+1
			}
			if len(h.at) > 0 {
				found = append(found, h)
			}
		}
	}
	return found
}

func (on *labels) letter(k string) (string, int, bool) {
	action := HintCopy
	for _, pre := range []string{"ctrl+", "super+"} {
		if rest, ok := strings.CutPrefix(k, pre); ok {
			k, action = rest, HintOpen
		}
	}
	if len(k) != 1 {
		return "", 0, false
	}
	if c := k[0]; c >= 'A' && c <= 'Z' {
		if action == HintCopy {
			action = HintType
		}
		k = strings.ToLower(k)
	}
	return k, action, strings.Contains(on.letters, k)
}

func (m *Mode) hintKey(k string) Effect {
	on := m.on
	defer func() { on.ver.Set(on.ver.Peek() + 1) }()
	if k == "backspace" && on.typed != "" {
		on.typed = on.typed[:len(on.typed)-1]
		if on.typed == "" {
			on.action = HintCopy
		}
		return Effect{}
	}
	letter, action, ok := on.letter(k)
	if k == "esc" || k == "q" && on.typed == "" && !ok {
		return Effect{Close: true, Ends: true}
	}
	if !ok {
		return Effect{}
	}
	typed, starts := on.typed+letter, false
	for i, p := range on.panes {
		for _, h := range p.hints {
			if h.label == typed {
				return Effect{Close: true, Ends: true, Hint: h.text, HintAction: max(on.action, action), From: on.ids[i], Here: on.here}
			}
			starts = starts || strings.HasPrefix(h.label, typed)
		}
	}
	if starts {
		on.typed, on.action = typed, max(on.action, action)
	}
	return Effect{}
}
