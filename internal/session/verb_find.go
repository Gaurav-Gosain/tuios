package session

import (
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

const (
	searchPatternMax = 512
	searchPaneBudget = 50 * time.Millisecond
	searchTextMax    = 400

	searchMaxDefault     = 200
	searchMaxCap         = 1000
	searchPerPaneDefault = 20
	searchPerPaneCap     = 200

	historyLimitDefault = 200
	historyLimitCap     = 2000
)

var searchCases = []string{"smart", "sensitive", "insensitive"}

func smartCaseInsensitive(mode, query string) bool {
	switch mode {
	case "sensitive":
		return false
	case "insensitive":
		return true
	}
	return !strings.ContainsFunc(query, unicode.IsUpper)
}

type searchPane struct {
	sess *Session
	win  WindowState
	pty  *PTY
}

func (d *Daemon) localPanes(cs *connState, names []string) ([]searchPane, *verbError) {
	var sessions []*Session
	if len(names) == 0 {
		sessions = d.manager.AllSessions()
	} else {
		seen := map[string]bool{}
		for _, name := range names {
			sess, verr := d.resolveVerbSession(cs, name)
			if verr != nil {
				return nil, verr
			}
			if !seen[sess.ID] {
				seen[sess.ID] = true
				sessions = append(sessions, sess)
			}
		}
	}
	var panes []searchPane
	for _, sess := range sessions {
		for _, w := range sess.GetState().Windows {
			if pty := sess.GetPTY(w.PTYID); pty != nil {
				panes = append(panes, searchPane{sess: sess, win: w, pty: pty})
			}
		}
	}
	last := make(map[*PTY]int64, len(panes))
	for _, p := range panes {
		last[p.pty] = p.pty.LastOutput()
	}
	sort.SliceStable(panes, func(i, j int) bool {
		a, b := panes[i], panes[j]
		return last[b.pty] < last[a.pty]
	})
	return panes, nil
}

const searchChunkRows = 256

func searchRowText(line uv.Line) string {
	return strings.TrimRight(vt.StripSixelMarkers(line.String()), " ")
}

func (p *PTY) scanScreenLocked() (screen []string, sbLen, trimmed0 int) {
	term := p.terminal
	sbLen = term.ScrollbackLen()
	width, height := term.Width(), term.Height()
	screen = make([]string, 0, height)
	var b strings.Builder
	for y := range height {
		b.Reset()
		for x := 0; x < width; x++ {
			cell := term.MainCellAt(x, y)
			if cell == nil || cell.Content == "" {
				b.WriteByte(' ')
				continue
			}
			b.WriteString(cell.Content)
			if cell.Width > 1 {
				x += cell.Width - 1
			}
		}
		screen = append(screen, strings.TrimRight(b.String(), " "))
	}
	if p.marks != nil {
		trimmed0 = p.marks.Trimmed()
	}
	return screen, sbLen, trimmed0
}

func (p *PTY) scanLiteralLines(deadline time.Time, query string, caseSensitive bool, fn func(row int, line string) bool) (bottom int, complete bool) {
	p.terminalMu.RLock()
	term := p.terminal
	if term == nil {
		p.terminalMu.RUnlock()
		return -1, true
	}
	screen, sbLen, trimmed0 := p.scanScreenLocked()
	p.terminalMu.RUnlock()

	bottom = sbLen + len(screen) - 1
	for y := len(screen) - 1; y >= 0; y-- {
		if !fn(sbLen+y, screen[y]) {
			return bottom, true
		}
	}
	type hitRow struct {
		row  int
		text string
	}
	var hitIdx []int
	var hits []hitRow
	next := sbLen
	for next > 0 {
		if time.Now().After(deadline) {
			return bottom, false
		}
		p.terminalMu.RLock()
		term = p.terminal
		if term == nil {
			p.terminalMu.RUnlock()
			return bottom, true
		}
		dropped := 0
		if p.marks != nil {
			dropped = p.marks.Trimmed() - trimmed0
		}
		hi := min(next-dropped, term.ScrollbackLen())
		if hi <= 0 {
			p.terminalMu.RUnlock()
			return bottom, true
		}
		lo := max(hi-searchChunkRows, 0)
		hitIdx = hitIdx[:0]
		lastIdx := -1
		term.SearchScrollback(lo, hi, query, caseSensitive, func(idx, _, _ int) bool {
			if idx != lastIdx {
				hitIdx = append(hitIdx, idx)
				lastIdx = idx
			}
			return true
		})
		hits = hits[:0]
		for _, idx := range hitIdx {
			hits = append(hits, hitRow{
				row:  idx + dropped,
				text: searchRowText(term.ScrollbackLine(idx)),
			})
		}
		p.terminalMu.RUnlock()
		for _, h := range slices.Backward(hits) {
			if !fn(h.row, h.text) {
				return bottom, true
			}
		}
		next = lo + dropped
	}
	return bottom, true
}

func (p *PTY) scanLines(deadline time.Time, fn func(row int, line string) bool) (bottom int, complete bool) {
	p.terminalMu.RLock()
	term := p.terminal
	if term == nil {
		p.terminalMu.RUnlock()
		return -1, true
	}
	screen, sbLen, trimmed0 := p.scanScreenLocked()
	p.terminalMu.RUnlock()

	bottom = sbLen + len(screen) - 1
	for y := len(screen) - 1; y >= 0; y-- {
		if !fn(sbLen+y, screen[y]) {
			return bottom, true
		}
	}
	next := sbLen
	chunk := make([]string, 0, searchChunkRows)
	var text []byte
	for next > 0 {
		if time.Now().After(deadline) {
			return bottom, false
		}
		p.terminalMu.RLock()
		term = p.terminal
		if term == nil {
			p.terminalMu.RUnlock()
			return bottom, true
		}
		dropped := 0
		if p.marks != nil {
			dropped = p.marks.Trimmed() - trimmed0
		}
		hi := min(next-dropped, term.ScrollbackLen())
		if hi <= 0 {
			p.terminalMu.RUnlock()
			return bottom, true
		}
		lo := max(hi-searchChunkRows, 0)
		chunk = chunk[:0]
		term.ScrollbackText(lo, hi, func(_, _ int, cells []vt.TextCell) bool {
			text = text[:0]
			for i := range cells {
				if c := cells[i].Content; len(c) == 1 {
					text = append(text, c[0])
				} else {
					text = append(text, c...)
				}
			}
			chunk = append(chunk, strings.TrimRight(vt.StripSixelMarkers(string(text)), " "))
			return true
		})
		p.terminalMu.RUnlock()
		for i := len(chunk) - 1; i >= 0; i-- {
			c := chunk[i]
			if !fn(lo+dropped+i, c) {
				return bottom, true
			}
		}
		next = lo + dropped
	}
	return bottom, true
}

func matchWindow(line string, from, to int) (text string, start, end int) {
	runeFrom := utf8.RuneCountInString(line[:from])
	runeTo := runeFrom + utf8.RuneCountInString(line[from:to])
	total := runeFrom + utf8.RuneCountInString(line[from:])
	if total <= searchTextMax {
		return line, runeFrom, runeTo
	}
	lead := max((searchTextMax-(runeTo-runeFrom))/2, 0)
	first := max(runeFrom-lead, 0)
	first = min(first, total-searchTextMax)
	runes := []rune(line)
	text = string(runes[first : first+searchTextMax])
	return text, runeFrom - first, min(runeTo-first, searchTextMax)
}

func (d *Daemon) verbSearchPanes(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Query    string   `json:"query"`
		Regex    bool     `json:"regex"`
		Case     string   `json:"case"`
		Sessions []string `json:"sessions"`
		Max      int      `json:"max"`
		PerPane  int      `json:"per_pane"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Query == "" {
		return nil, invalidParam("query", "query is required: the text to find")
	}
	if len(p.Query) > searchPatternMax {
		return nil, invalidParam("query", "query is longer than 512 bytes. Use a shorter query")
	}
	if p.Case != "" && !slices.Contains(searchCases, p.Case) {
		return nil, invalidParam("case", "case is smart, sensitive or insensitive", searchCases...)
	}
	pattern := p.Query
	if !p.Regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	insensitive := smartCaseInsensitive(p.Case, p.Query)
	if insensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, invalidParam("query", "query is not a valid regular expression: "+err.Error())
	}
	if re.MatchString("") {
		return nil, invalidParam("query", "the pattern matches an empty line, so it matches every row. Use a pattern that needs at least one character")
	}
	limit := clampCount(p.Max, searchMaxDefault, searchMaxCap)
	perPane := clampCount(p.PerPane, searchPerPaneDefault, searchPerPaneCap)

	panes, verr := d.localPanes(cs, p.Sessions)
	if verr != nil {
		return nil, verr
	}
	matches := make([]map[string]any, 0)
	truncated := false
	searched := 0
	for _, pane := range panes {
		if len(matches) >= limit {
			truncated = true
			break
		}
		searched++
		found := 0
		visit := func(row int, line string) bool {
			if line == "" {
				return true
			}
			loc := re.FindStringIndex(line)
			if loc == nil {
				return true
			}
			if found >= perPane || len(matches) >= limit {
				truncated = true
				return false
			}
			text, start, end := matchWindow(line, loc[0], loc[1])
			matches = append(matches, map[string]any{
				"session":   pane.sess.Name(),
				"window":    pane.win.ID,
				"name":      windowLabelOf(&pane.win),
				"workspace": pane.win.Workspace,
				"row":       row,
				"text":      text,
				"start":     start,
				"end":       end,
				"age_rows":  -row,
			})
			found++
			return true
		}
		var bottom int
		var complete bool
		if p.Regex {
			bottom, complete = pane.pty.scanLines(time.Now().Add(searchPaneBudget), visit)
		} else {
			bottom, complete = pane.pty.scanLiteralLines(time.Now().Add(searchPaneBudget), p.Query, !insensitive, visit)
		}
		if !complete {
			truncated = true
		}
		for _, m := range matches[len(matches)-found:] {
			m["age_rows"] = bottom - m["row"].(int)
		}
	}
	return map[string]any{
		"matches":        matches,
		"panes_searched": searched,
		"truncated":      truncated,
	}, nil
}

func clampCount(v, def, limit int) int {
	if v <= 0 {
		return def
	}
	return min(v, limit)
}

func (d *Daemon) verbCommandHistory(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		Limit   int    `json:"limit"`
		Query   string `json:"query"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	limit := clampCount(p.Limit, historyLimitDefault, historyLimitCap)
	var panes []searchPane
	switch {
	case p.Window != "":
		sess, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		state := sess.GetState()
		idx, err := findWindowStateIndex(state.Windows, p.Window)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		w := state.Windows[idx]
		if pty := sess.GetPTY(w.PTYID); pty != nil {
			panes = []searchPane{{sess: sess, win: w, pty: pty}}
		}
	case p.Session != "":
		var verr *verbError
		if panes, verr = d.localPanes(cs, []string{p.Session}); verr != nil {
			return nil, verr
		}
	default:
		panes, _ = d.localPanes(cs, nil)
	}
	insensitive := smartCaseInsensitive("smart", p.Query)
	query := p.Query
	if insensitive {
		query = strings.ToLower(query)
	}

	type row struct {
		finished time.Time
		seq      uint64
		data     map[string]any
	}
	var rows []row
	for _, pane := range panes {
		records := pane.pty.shell.commandHistory()
		origin := 0
		if pane.pty.marks != nil {
			origin = pane.pty.marks.Trimmed()
		}
		seen := map[string]bool{}
		for _i := len(records) - 1; _i >= 0; _i-- {
			r := records[_i]
			if seen[r.Cmdline] {
				continue
			}
			seen[r.Cmdline] = true
			if query != "" {
				hay := r.Cmdline
				if insensitive {
					hay = strings.ToLower(hay)
				}
				if !strings.Contains(hay, query) {
					continue
				}
			}
			var exit any
			if r.Exit != nil {
				exit = *r.Exit
			}
			promptRow := r.PromptOrigin - origin
			if promptRow < 0 {
				promptRow = -1
			}
			rows = append(rows, row{
				finished: r.Started.Add(r.Duration),
				seq:      r.Seq,
				data: map[string]any{
					"session":     pane.sess.Name(),
					"window":      pane.win.ID,
					"name":        windowLabelOf(&pane.win),
					"seq":         r.Seq,
					"cmdline":     r.Cmdline,
					"exit":        exit,
					"at":          r.Started.UnixMilli(),
					"duration_ms": r.Duration.Milliseconds(),
					"cwd":         r.Cwd,
					"row":         promptRow,
				},
			})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if c := b.finished.Compare(a.finished); c != 0 {
			return c < 0
		}
		return b.seq < a.seq
	})
	commands := make([]map[string]any, 0, min(len(rows), limit))
	for _, r := range rows[:min(len(rows), limit)] {
		commands = append(commands, r.data)
	}
	return map[string]any{"commands": commands}, nil
}

func findVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "search-panes", scope: scopeGlobal, link: needList, handler: (*Daemon).verbSearchPanes},
		{name: "time-marks", scope: scopeRead, link: needList, handler: (*Daemon).verbTimeMarks},
		{name: "command-history", scope: scopeRead, link: needList, handler: (*Daemon).verbCommandHistory},
		{name: "list-ports", scope: scopeRead, link: needList, handler: (*Daemon).verbListPorts},
		{name: "pane-usage", scope: scopeRead, link: needList, handler: (*Daemon).verbPaneUsage},
	})
}
