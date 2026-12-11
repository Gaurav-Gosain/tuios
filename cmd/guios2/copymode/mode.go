// Package copymode is copy mode of a guios2 terminal pane: the pane's
// text and history as rows, moved through with vi keys, selected, searched
// and copied, and hints, which label the links, paths and hashes on the
// pane for copying with one or two letters.
package copymode

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type visual int

const (
	visualNone visual = iota
	visualChar
	visualLine
	visualBlock
)

// Hint actions: copy the text, type it into the pane, or open it.
const (
	HintCopy = iota
	HintType
	HintOpen
)

// Effect is what a key asks of the pane beyond copy mode itself.
type Effect struct {
	// Close ends copy mode.
	Close bool
	// Copy is text to put on the clipboard.
	Copy string
	// Hint is the text of the hint chosen, and HintAction what to do with
	// it.
	Hint       string
	HintAction int
}

type hint struct {
	y, x, n int
	text    string
	label   string
}

// Mode is copy mode on one pane. It changes only through Key, Text and
// Point, on the UI goroutine.
type Mode struct {
	rows   [][]rune
	wraps  []bool
	hist   []byte
	cols   int
	styles [][]cellStyle
	dark   bool
	cy, cx int
	top    int
	shown  int
	visual visual
	ay, ax int

	count   int
	pending string
	find    string

	query     string
	searching bool
	back      bool
	editing   string

	message string

	hints      []hint
	typed      string
	hintAction int

	// Translate maps a key to the native key of the action the user bound
	// it to in the copy mode table. Nil keeps every key.
	Translate func(k string) (string, bool)
}

var hintPattern = regexp.MustCompile(`https?://[^\s'"<>()]+|(?:~|\.{1,2})?/[\w.@%+-]+(?:/[\w.@%+-]*)*|\b[0-9a-f]{7,40}\b|\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`)

const hintLabels = "asdfghjklqwertyuiopzxcvbnm"

// New returns copy mode on a pane cols wide. hist is the pane's history
// with its colours, as Terminal.History gives it. With no history, text is
// the pane's plain text.
func New(hist []byte, text string, cols int) *Mode {
	m := &Mode{cols: cols, dark: true}
	th := terminal.DarkTheme()
	if m.hist = hist; len(hist) > 0 {
		lines, styles := styledLines(hist, th)
		m.rows, m.styles, m.wraps = wrapStyled(lines, styles, cols)
	} else {
		m.rows, m.wraps = wrapRows(text, cols)
	}
	m.cy = len(m.rows) - 1
	for m.cy > 0 && len(m.rows[m.cy]) == 0 {
		m.cy--
	}
	m.cx = len(m.rows[m.cy])
	m.shown = 30
	m.top = max(0, m.cy-m.shown+1)
	m.message = locales.CopyModeHint()
	m.clamp()
	return m
}

func (m *Mode) restyle(th *terminal.Theme, dark bool) {
	if m.dark == dark || len(m.hist) == 0 {
		return
	}
	m.dark = dark
	lines, styles := styledLines(m.hist, th)
	if _, st, _ := wrapStyled(lines, styles, m.cols); len(st) == len(m.rows) {
		m.styles = st
	}
}

// Hints labels the links, paths, hashes and addresses on the last rows
// of the pane. It reports false when there are none.
func (m *Mode) Hints() bool { return m.hintsFrom(max(0, len(m.rows)-m.shown)) }

func (m *Mode) hintsFrom(first int) bool {
	var hints []hint
	for y := first; y < min(first+m.shown, len(m.rows)); y++ {
		row := string(m.rows[y])
		for _, r := range hintPattern.FindAllStringIndex(row, -1) {
			text := row[r[0]:r[1]]
			if len(text) < 3 {
				continue
			}
			x := utf8.RuneCountInString(row[:r[0]])
			hints = append(hints, hint{y: y, x: x, n: utf8.RuneCountInString(text), text: text})
		}
	}
	if len(hints) == 0 {
		return false
	}
	two := len(hints) > len(hintLabels)
	for i := range hints {
		if two {
			hints[i].label = string(hintLabels[i/len(hintLabels)%len(hintLabels)]) + string(hintLabels[i%len(hintLabels)])
		} else {
			hints[i].label = string(hintLabels[i])
		}
	}
	m.hints, m.typed, m.hintAction = hints, "", HintCopy
	m.top = first
	m.message = locales.CopyModeHintsHint()
	return true
}

// Search opens the search prompt, backward with back.
func (m *Mode) Search(back bool) {
	m.searching, m.back, m.editing = true, back, ""
}

func hintLetter(k string) (string, int, bool) {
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
	return k, action, true
}

func (m *Mode) hintKey(k string) Effect {
	if k == "esc" || k == "q" && m.typed == "" {
		return Effect{Close: true}
	}
	if k == "backspace" && m.typed != "" {
		m.typed = m.typed[:len(m.typed)-1]
		return Effect{}
	}
	letter, action, ok := hintLetter(k)
	if !ok {
		return Effect{}
	}
	m.typed += letter
	m.hintAction = max(m.hintAction, action)
	any := false
	for _, h := range m.hints {
		if h.label == m.typed {
			return Effect{Close: true, Hint: h.text, HintAction: m.hintAction}
		}
		any = any || strings.HasPrefix(h.label, m.typed)
	}
	if !any {
		m.typed, m.hintAction = "", HintCopy
	}
	return Effect{}
}

func wrapRows(text string, cols int) ([][]rune, []bool) {
	cols = max(cols, 1)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var rows [][]rune
	var wraps []bool
	for _, l := range lines {
		r := []rune(strings.TrimRight(l, " "))
		for len(r) > cols {
			rows, wraps = append(rows, r[:cols]), append(wraps, true)
			r = r[cols:]
		}
		rows, wraps = append(rows, r), append(wraps, false)
	}
	if len(rows) == 0 {
		rows, wraps = [][]rune{{}}, []bool{false}
	}
	return rows, wraps
}

// Text takes text typed in copy mode, a key per rune.
func (m *Mode) Text(text string) Effect {
	var out Effect
	for _, r := range text {
		k := string(r)
		if r == ' ' {
			k = "space"
		}
		e := m.Key(k)
		if e.Copy != "" {
			out.Copy = e.Copy
		}
		if e.Close {
			e.Copy = out.Copy
			return e
		}
	}
	return out
}

// Key takes a key, in the words of the config ("ctrl+u", "G", "esc").
func (m *Mode) Key(k string) Effect {
	m.message = ""
	if m.hints != nil {
		return m.hintKey(k)
	}
	if m.searching {
		m.searchKey(k)
		return Effect{}
	}
	if m.pending != "" {
		p := m.pending
		m.pending = ""
		if p == "g" {
			if k == "g" {
				m.cy, m.cx = max(m.takeCount(1), 1)-1, 0
				if m.count == 0 && m.cy >= len(m.rows) {
					m.cy = len(m.rows) - 1
				}
				m.clamp()
			}
			m.count = 0
			return Effect{}
		}
		if utf8.RuneCountInString(k) == 1 || k == "space" {
			if k == "space" {
				k = " "
			}
			m.find = p + k
			n := m.takeCount(1)
			for range n {
				m.findChar(p, []rune(k)[0])
			}
		}
		m.count = 0
		return Effect{}
	}
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' || k == "0" && m.count > 0 {
		m.count = min(m.count*10+int(k[0]-'0'), 99999)
		m.message = strconv.Itoa(m.count)
		return Effect{}
	}
	if m.Translate != nil {
		var ok bool
		if k, ok = m.Translate(k); !ok {
			m.count = 0
			return Effect{}
		}
	}
	n := m.takeCount(1)
	half := max(m.shown/2, 1)
	switch k {
	case "q", "esc":
		if m.visual != visualNone && k == "esc" {
			m.visual = visualNone
			return Effect{}
		}
		return Effect{Close: true}
	case "i":
		return Effect{Close: true}
	case "h", "left":
		m.cx = max(m.cx-n, 0)
	case "l", "right":
		m.cx = min(m.cx+n, max(len(m.rows[m.cy])-1, 0))
	case "j", "down", "enter":
		m.cy = min(m.cy+n, len(m.rows)-1)
	case "k", "up":
		m.cy = max(m.cy-n, 0)
	case "w", "W", "b", "B", "e", "E":
		for range n {
			m.word(k)
		}
	case "0", "home":
		m.cx = 0
	case "^":
		m.cx = firstNonBlank(m.rows[m.cy])
	case "$", "end":
		m.cx = max(len(m.rows[m.cy])-1, 0)
	case "ctrl+u":
		m.cy, m.top = max(m.cy-half*n, 0), max(m.top-half*n, 0)
	case "ctrl+d":
		m.cy, m.top = min(m.cy+half*n, len(m.rows)-1), m.top+half*n
	case "ctrl+b", "pgup":
		m.cy, m.top = max(m.cy-m.shown*n, 0), max(m.top-m.shown*n, 0)
	case "ctrl+f", "pgdown":
		m.cy, m.top = min(m.cy+m.shown*n, len(m.rows)-1), m.top+m.shown*n
	case "g":
		m.count = n
		if n == 1 {
			m.count = 0
		}
		m.pending = "g"
		return Effect{}
	case "G":
		m.cy = len(m.rows) - 1
		if n > 1 || m.count > 0 {
			m.cy = min(n, len(m.rows)) - 1
		}
		m.cx = 0
	case "H":
		m.cy = m.top
	case "M":
		m.cy = min(m.top+m.shown/2, len(m.rows)-1)
	case "L":
		m.cy = min(m.top+m.shown-1, len(m.rows)-1)
	case "{", "}":
		for range n {
			m.paragraph(k == "}")
		}
		m.cx = 0
	case "%":
		m.matchBracket()
	case "f", "F", "t", "T":
		m.count = n
		if n == 1 {
			m.count = 0
		}
		m.pending = k
		return Effect{}
	case ";", ",":
		if len(m.find) >= 2 {
			p, ch := m.find[:1], []rune(m.find[1:])[0]
			if k == "," {
				p = map[string]string{"f": "F", "F": "f", "t": "T", "T": "t"}[p]
			}
			for range n {
				m.findChar(p, ch)
			}
		}
	case "/", "?":
		m.Search(k == "?")
		return Effect{}
	case "n", "N":
		if m.query == "" {
			return Effect{}
		}
		for range n {
			if !m.search(m.back != (k == "N")) {
				m.message = locales.CopyModeNotFound(m.query)
				break
			}
		}
	case "ctrl+l":
		m.query = ""
	case "s":
		if !m.hintsFrom(m.top) {
			m.message = locales.CopyModeNoHints()
		}
		return Effect{}
	case "v", "V", "ctrl+v":
		v := map[string]visual{"v": visualChar, "V": visualLine, "ctrl+v": visualBlock}[k]
		switch {
		case m.visual == v:
			m.visual = visualNone
		case m.visual == visualNone:
			m.visual, m.ay, m.ax = v, m.cy, m.cx
		default:
			m.visual = v
		}
	case "o":
		if m.visual != visualNone {
			m.cy, m.cx, m.ay, m.ax = m.ay, m.ax, m.cy, m.cx
		}
	case "y", "c":
		if m.visual == visualNone {
			return Effect{}
		}
		text := m.selected()
		m.visual = visualNone
		m.message = locales.CopyModeYanked(strconv.Itoa(utf8.RuneCountInString(text)))
		m.clamp()
		return Effect{Copy: text}
	}
	m.clamp()
	return Effect{}
}

func (m *Mode) searchKey(k string) {
	switch k {
	case "esc":
		m.searching = false
	case "enter":
		m.searching = false
		if m.editing != "" {
			m.query = m.editing
		}
		if m.query != "" && !m.search(m.back) {
			m.message = locales.CopyModeNotFound(m.query)
		}
		m.clamp()
	case "backspace":
		if r := []rune(m.editing); len(r) > 0 {
			m.editing = string(r[:len(r)-1])
		} else {
			m.searching = false
		}
	case "space":
		m.editing += " "
	default:
		if utf8.RuneCountInString(k) == 1 {
			m.editing += k
		}
	}
}

// Point puts the cursor on row y, column x of the shown rows, as a press
// does; with drag, it moves it there and selects from where the press was.
func (m *Mode) Point(y, x int, drag bool) {
	if m.hints != nil || m.searching {
		return
	}
	m.cy, m.cx = m.top+y, x
	m.clamp()
	if !drag {
		m.visual = visualNone
		m.ay, m.ax = m.cy, m.cx
	} else if m.visual == visualNone && (m.cy != m.ay || m.cx != m.ax) {
		m.visual = visualChar
	}
	m.message = ""
}

// SetShown sets how many rows show, and keeps the cursor in them.
func (m *Mode) SetShown(n int) {
	if n > 0 && n != m.shown {
		m.shown = n
		m.clamp()
	}
}

func (m *Mode) takeCount(def int) int {
	n := m.count
	m.count = 0
	if n == 0 {
		return def
	}
	return n
}

func (m *Mode) clamp() {
	m.cy = min(max(m.cy, 0), len(m.rows)-1)
	m.cx = min(max(m.cx, 0), max(len(m.rows[m.cy])-1, 0))
	shown := max(m.shown, 1)
	m.top = min(max(m.top, 0), max(len(m.rows)-shown, 0))
	if m.cy < m.top {
		m.top = m.cy
	}
	if m.cy >= m.top+shown {
		m.top = m.cy - shown + 1
	}
}

func firstNonBlank(r []rune) int {
	for i, c := range r {
		if !unicode.IsSpace(c) {
			return i
		}
	}
	return 0
}

func class(r rune, big bool) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case big || unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
		return 1
	}
	return 2
}

func (m *Mode) at(y, x int) rune {
	if x < len(m.rows[y]) {
		return m.rows[y][x]
	}
	return ' '
}

func (m *Mode) step(y, x *int, fwd bool) bool {
	if fwd {
		if *x+1 < len(m.rows[*y]) {
			*x++
			return true
		}
		if *y+1 < len(m.rows) {
			*y, *x = *y+1, 0
			return true
		}
		return false
	}
	if *x > 0 {
		*x--
		return true
	}
	if *y > 0 {
		*y--
		*x = max(len(m.rows[*y])-1, 0)
		return true
	}
	return false
}

func (m *Mode) word(k string) {
	big := k == "W" || k == "B" || k == "E"
	y, x := m.cy, m.cx
	cls := func() int {
		if x >= len(m.rows[y]) {
			return 0
		}
		return class(m.rows[y][x], big)
	}
	switch strings.ToLower(k) {
	case "w":
		c0 := cls()
		row := y
		for cls() == c0 && c0 != 0 && y == row {
			if !m.step(&y, &x, true) {
				return
			}
		}
		for cls() == 0 {
			if len(m.rows[y]) == 0 && y != row {
				break
			}
			if !m.step(&y, &x, true) {
				break
			}
		}
	case "e":
		if !m.step(&y, &x, true) {
			return
		}
		for cls() == 0 {
			if !m.step(&y, &x, true) {
				return
			}
		}
		c0 := cls()
		for {
			ny, nx := y, x
			if !m.step(&ny, &nx, true) || ny != y {
				break
			}
			if nx >= len(m.rows[ny]) || class(m.rows[ny][nx], big) != c0 {
				break
			}
			y, x = ny, nx
		}
	case "b":
		if !m.step(&y, &x, false) {
			return
		}
		for cls() == 0 {
			if !m.step(&y, &x, false) {
				break
			}
		}
		c0 := cls()
		for {
			ny, nx := y, x
			if !m.step(&ny, &nx, false) || ny != y {
				break
			}
			if class(m.rows[ny][nx], big) != c0 {
				break
			}
			y, x = ny, nx
		}
	}
	m.cy, m.cx = y, x
}

func (m *Mode) paragraph(down bool) {
	d := -1
	if down {
		d = 1
	}
	y := m.cy + d
	for y > 0 && y < len(m.rows)-1 && len(m.rows[y]) != 0 {
		y += d
	}
	m.cy = min(max(y, 0), len(m.rows)-1)
}

func (m *Mode) matchBracket() {
	pairs := map[rune]rune{'(': ')', '[': ']', '{': '}', ')': '(', ']': '[', '}': '{'}
	row := m.rows[m.cy]
	x := m.cx
	for x < len(row) && pairs[row[x]] == 0 {
		x++
	}
	if x >= len(row) {
		return
	}
	open := row[x]
	want := pairs[open]
	fwd := strings.ContainsRune("([{", open)
	y, depth := m.cy, 0
	for m.step(&y, &x, fwd) {
		switch m.at(y, x) {
		case open:
			depth++
		case want:
			if depth == 0 {
				m.cy, m.cx = y, x
				return
			}
			depth--
		}
	}
}

func (m *Mode) findChar(p string, ch rune) {
	row := m.rows[m.cy]
	switch p {
	case "f", "t":
		start := m.cx + 1
		if p == "t" {
			start++
		}
		for x := start; x < len(row); x++ {
			if row[x] == ch {
				m.cx = x
				if p == "t" {
					m.cx = x - 1
				}
				return
			}
		}
	case "F", "T":
		start := m.cx - 1
		if p == "T" {
			start--
		}
		for x := start; x >= 0; x-- {
			if row[x] == ch {
				m.cx = x
				if p == "T" {
					m.cx = x + 1
				}
				return
			}
		}
	}
}

func (m *Mode) search(up bool) bool {
	q := []rune(m.query)
	fold := strings.ToLower(m.query) == m.query
	match := func(y, x int) bool {
		row := m.rows[y]
		if x+len(q) > len(row) {
			return false
		}
		for i, r := range q {
			c := row[x+i]
			if fold {
				c = unicode.ToLower(c)
			}
			if c != r {
				return false
			}
		}
		return true
	}
	y, x := m.cy, m.cx
	total := 0
	for _, r := range m.rows {
		total += len(r) + 1
	}
	for range total {
		if !m.step(&y, &x, !up) {
			if up {
				y = len(m.rows) - 1
				x = max(len(m.rows[y])-1, 0)
			} else {
				y, x = 0, 0
			}
		}
		if match(y, x) {
			m.cy, m.cx = y, x
			return true
		}
	}
	return false
}

func (m *Mode) span(y int) (from, to int, ok bool) {
	if m.visual == visualNone {
		return 0, 0, false
	}
	y0, x0, y1, x1 := m.ay, m.ax, m.cy, m.cx
	if y0 > y1 || y0 == y1 && x0 > x1 {
		y0, x0, y1, x1 = y1, x1, y0, x0
	}
	if y < y0 || y > y1 {
		return 0, 0, false
	}
	n := len(m.rows[y])
	switch m.visual {
	case visualLine:
		return 0, max(n, 1), true
	case visualBlock:
		l, r := min(m.ax, m.cx), max(m.ax, m.cx)
		return l, r + 1, true
	}
	from, to = 0, max(n, 1)
	if y == y0 {
		from = x0
	}
	if y == y1 {
		to = x1 + 1
	}
	return from, to, true
}

func (m *Mode) selected() string {
	var b strings.Builder
	for y := range m.rows {
		from, to, ok := m.span(y)
		if !ok {
			continue
		}
		row := m.rows[y]
		from, to = min(from, len(row)), min(to, len(row))
		part := string(row[from:to])
		if m.visual != visualBlock && y < len(m.wraps) && m.wraps[y] && y < max(m.ay, m.cy) {
			b.WriteString(part)
			continue
		}
		b.WriteString(strings.TrimRight(part, " "))
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}
