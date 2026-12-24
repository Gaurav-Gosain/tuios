package editor

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/cellstr"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

var looksOnly = map[string]bool{"version": true, "role": true, "h": true, "w": true, "min-h": true, "max-h": true, "min-w": true, "max-w": true, "pad": true, "gap": true,
	"align": true, "justify": true, "kind": true, "cols": true, "grow": true, "wrap": true, "enter": true, "exit": true, "stagger": true, "dir": true, "donut": true,
	"state": true, "bind": true, "bold": true, "fg": true, "graphics": true, "collapse": true, "sort": true, "submit": true}

var ownNames = regexp.MustCompile(`^(todo(_?\d+)?|text|done)$`)

func insideOf(src []byte) ([]string, error) {
	limits := tml.PersonLimits()
	root, err := tml.ParseXML(src, &tml.ParseOptions{Limits: &limits})
	if err != nil {
		return nil, err
	}
	var out []string
	add := func(s string) {
		if s = strings.Join(strings.Fields(tml.Sanitize(s)), " "); s != "" && !ownNames.MatchString(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	quoted := func(s string) {
		for _, q := range quotedWords.FindAllString(s, -1) {
			if w := unquote(q[1 : len(q)-1]); stateKey(w) == "" {
				add(w)
			}
		}
	}
	words := func(s string) {
		if isLive(s) {
			quoted(s)
			for i, part := range strings.Split(s, "{") {
				if _, after, ok := strings.Cut(part, "}"); ok || i == 0 {
					add(map[bool]string{true: after, false: part}[ok])
				}
			}
			return
		}
		add(plain(s))
	}
	rows := func(raw json.RawMessage) bool {
		list, ok := records(raw)
		if !ok {
			return false
		}
		if len(list) > 0 && !slices.ContainsFunc(list, func(r record) bool { return !r.sample() }) {
			names := slices.DeleteFunc(slices.Clone(list[0].keys), func(s string) bool { return s == sampleKey })
			add(strconv.Itoa(len(list)) + " rows of made-up samples")
			for _, r := range list {
				for _, k := range names {
					if s := shown(r.vals[k]); !isNumber(r.vals[k]) && !slices.Contains(sampleNames[:], s) {
						add(s)
					}
				}
			}
			return true
		}
		for i, r := range list {
			if r.vals == nil {
				add(shown(r.one))
				continue
			}
			if i == 0 {
				add("Rows with these names: " + strings.Join(r.keys, ", "))
			}
			cells := make([]string, 0, len(r.keys))
			for _, k := range r.keys {
				cells = append(cells, shown(r.vals[k]))
			}
			add(strings.Join(cells, ", "))
		}
		return true
	}
	root.Walk(func(n *tml.Node, _ string) bool {
		if n.IsText() {
			words(n.Text)
			return true
		}
		for _, a := range n.Attrs {
			v := a.Value.Text()
			switch {
			case looksOnly[a.Name], a.Name == "id" && (isSample(n) || n.Type == "tml"):
			case a.Name == "src" && strings.HasPrefix(v, "data:"):
				add("A picture")
			case strings.HasPrefix(a.Name, "on-"):
				quoted(v)
			case stateKey(v) != "":
			case strings.HasPrefix(strings.TrimSpace(v), "[") && rows(json.RawMessage(v)):
			default:
				words(v)
			}
		}
		return true
	})
	st := stateOf(root)
	for _, k := range st.keys {
		if isNumber(st.vals[k]) {
			add("The number " + shown(st.vals[k]))
		} else if !rows(st.vals[k]) && len(st.vals[k]) > 2 {
			add(shown(st.vals[k]))
		}
	}
	return out, nil
}

func broken(s string, w int) string {
	var b strings.Builder
	n := 0
	for one, k := range cellstr.Graphemes(s) {
		if one == " " {
			n = -k
		} else if n+k > w {
			b.WriteByte(' ')
			n = 0
		}
		b.WriteString(one)
		n += k
	}
	return b.String()
}

type contents struct {
	src   []byte
	lines []string
	top   int
	room  int
	read  bool
}

func (m *makeApp) look() {
	if m.saving {
		return
	}
	src, _, err := share(*m.e.doc, m.own)
	if err == nil {
		var lines []string
		if lines, err = insideOf(src); err == nil {
			m.inside, m.at = &contents{src: src, lines: lines}, 0
			return
		}
	}
	m.e.fail(err)
}

func (m *makeApp) lookKey(ev ui.Event) bool {
	n := m.inside
	switch {
	case n == nil:
		return false
	case ev.Is("esc"):
		m.inside, m.at = nil, -1
	case ev.Is("down", "j"):
		n.top++
	case ev.Is("up", "k"):
		n.top--
	case ev.Is("pgdown"):
		n.top += max(n.room-1, 1)
	case ev.Is("pgup"):
		n.top -= max(n.room-1, 1)
	default:
		return false
	}
	return true
}

func (m *makeApp) drawInside() {
	e, n := m.e, m.inside
	p, h, r := &e.p, e.p.h, e.geo.list
	x, end := r.X+2, r.X+r.W-2
	w, y := end-x, r.Y+1
	say := func(s string, ink token.RGB, bold bool) {
		for _, l := range wrap(s, w) {
			p.text(x, y, l, ink, bold)
			y++
		}
	}
	say("This goes to your friend", h.ink, true)
	say("Read it first. Nothing is saved yet.", h.dim, false)
	y++
	var lines []string
	for _, s := range n.lines {
		for i, l := range wrap(broken(s, w-2), w-2) {
			lines = append(lines, map[bool]string{true: "· ", false: "  "}[i == 0]+l)
		}
	}
	last := r.Y + r.H - 5
	n.room = max(last-y, 1)
	n.top = max(min(n.top, len(lines)-n.room), 0)
	for i := n.top; i < len(lines) && i < n.top+n.room; i++ {
		p.text(x, y, cut(lines[i], w), h.ink, false)
		y++
	}
	more := ""
	if left := len(lines) - n.top - n.room; left > 0 {
		more = strconv.Itoa(left) + " more lines below"
	} else if n.top > 0 {
		more = "This is the end"
	}
	p.text(x, last, cut(more, w), h.dim, false)
	if n.top+n.room >= len(lines) {
		n.read = true
	}
	label, do, back := " Save this copy ", m.save, " Go back "
	if ui.Width(label+back)+5 > w {
		label = " Save it "
	}
	if !n.read {
		label, do = " Show more ", func() { n.top += max(n.room-1, 1) }
	}
	k := m.hitPill(x, last+2, label, h.green, h.on, do) + 1
	m.hitPill(x+k, last+2, back, token.Mix(h.bg, h.dim, 0.5), h.ink, func() { m.inside, m.at = nil, -1 })
}
