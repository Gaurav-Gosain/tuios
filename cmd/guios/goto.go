package main

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type gotoKind int

const (
	gotoAgent gotoKind = iota
	gotoSession
	gotoWorkspace
	gotoPane
)

var gotoSigils = map[byte]gotoKind{'@': gotoAgent, '#': gotoSession, '!': gotoWorkspace}

type gotoState struct {
	open    bool
	query   string
	index   int
	list    ui.ListState
	reveal  bool
	closing string
	key     ui.Key
}

type gotoRow struct {
	kind    gotoKind
	head    bool
	sid     string
	pane    *proto.Pane
	ws      int
	title   string
	detail  string
	trail   string
	current bool
	status  proto.Status
	score   int
	hits    []int
}

const gotoW = 680

func (a *App) openGoto(query string) {
	a.go2 = gotoState{open: true, query: query, reveal: true, list: a.go2.list}
	rows := a.gotoRows()
	a.go2.index = gotoFirst(rows, a.lastSession)
}

func gotoFirst(rows []gotoRow, last string) int {
	first := -1
	for i, r := range rows {
		if r.head || r.current {
			continue
		}
		if r.kind == gotoSession && r.sid == last {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return max(first, gotoNextItem(rows, 0))
}

func gotoNextItem(rows []gotoRow, i int) int {
	for ; i < len(rows); i++ {
		if !rows[i].head {
			return i
		}
	}
	return 0
}

func gotoParse(q string) (kind gotoKind, only bool, rest string) {
	q = strings.TrimSpace(q)
	if q != "" {
		if k, ok := gotoSigils[q[0]]; ok {
			return k, true, strings.TrimSpace(q[1:])
		}
	}
	return 0, false, q
}

func (a *App) gotoAll() []gotoRow {
	var agents, sessions, workspaces, panes []gotoRow
	for _, g := range a.groups() {
		for _, s := range g.sessions {
			name, label, h := a.railName(s), a.railLabel(s), a.hostOf(s.ID)
			here := s.ID == a.selected
			focus := a.focusOf(s)
			var where []string
			if h.remote() {
				where = append(where, h.name)
			}
			if p := g.project.Name; p != "" && g.project.ID != "" && p != name && p != locales.PaletteSessions() {
				where = append(where, p)
			}
			n := len(s.Panes) + len(s.Others)
			sessions = append(sessions, gotoRow{kind: gotoSession, sid: s.ID, title: label,
				detail: strings.Join(where, " · "), trail: locales.GotoPaneCount(n), current: here,
				status: s.Status})
			multi := len(s.Workspaces) > 1
			for _, w := range s.Workspaces {
				title := locales.PaletteWorkspace(itoa(w.N))
				if w.Name != "" {
					title = w.Name
				}
				workspaces = append(workspaces, gotoRow{kind: gotoWorkspace, sid: s.ID, ws: w.N, title: title,
					detail: label, trail: locales.GotoPaneCount(w.Panes), current: here && w.N == s.Workspace, status: w.Status})
			}
			add := func(p *proto.Pane, ws int) {
				if p.Surface != "" {
					return
				}
				detail := []string{label}
				if multi {
					detail = append(detail, locales.PaletteWorkspace(itoa(ws)))
				}
				if dir := h.shortDir(p.WorkDir()); dir != "" && dir != name && dir != p.PaneName() {
					detail = append(detail, dir)
				}
				r := gotoRow{kind: gotoPane, sid: s.ID, pane: p, ws: ws, title: p.PaneName(),
					detail: strings.Join(detail, " · "), current: here && p.ID == focus, status: p.Status}
				if gotoIsAgent(p) {
					r.kind, r.trail = gotoAgent, gotoStateWord(p.Status)
					agents = append(agents, r)
					return
				}
				panes = append(panes, r)
			}
			for i := range s.Panes {
				add(&s.Panes[i], s.Workspace)
			}
			for i := range s.Others {
				add(&s.Others[i], s.Others[i].Workspace)
			}
		}
	}
	slices.SortStableFunc(agents, func(x, y gotoRow) int { return cmp.Compare(gotoUrgency(x.status), gotoUrgency(y.status)) })
	slices.SortStableFunc(workspaces, func(x, y gotoRow) int {
		return cmp.Compare(b2i(x.sid != a.selected), b2i(y.sid != a.selected))
	})
	return slices.Concat(agents, sessions, workspaces, panes)
}

func gotoUrgency(s proto.Status) int {
	switch s {
	case proto.Waiting:
		return 0
	case proto.Failed:
		return 1
	case proto.Working:
		return 2
	}
	return 3
}

func gotoStateWord(s proto.Status) string {
	switch s {
	case proto.Waiting:
		return locales.StatusNeedsYou()
	case proto.Failed:
		return locales.StatusFailed()
	case proto.Working:
		return locales.StatusWorking()
	}
	return ""
}

func (a *App) gotoRows() []gotoRow {
	kind, only, q := gotoParse(a.go2.query)
	var m fuzzy.Matcher
	var found []gotoRow
	for _, r := range a.gotoAll() {
		if only && r.kind != kind {
			continue
		}
		if q != "" {
			it := paletteItem{title: r.title, detail: r.detail}
			sc, hits, ok := paletteMatch(&m, q, &it)
			if !ok {
				continue
			}
			r.score, r.hits = sc, hits
		}
		found = append(found, r)
	}
	if q != "" {
		slices.SortStableFunc(found, func(x, y gotoRow) int {
			if x.kind != y.kind {
				return cmp.Compare(x.kind, y.kind)
			}
			return cmp.Compare(y.score, x.score)
		})
	}
	var rows []gotoRow
	for i, r := range found {
		if i == 0 || found[i-1].kind != r.kind {
			n := 0
			for _, o := range found[i:] {
				if o.kind == r.kind {
					n++
				}
			}
			rows = append(rows, gotoRow{head: true, kind: r.kind, title: gotoKindName(r.kind), trail: itoa(n)})
		}
		rows = append(rows, r)
	}
	return rows
}

func gotoKindName(k gotoKind) string {
	switch k {
	case gotoAgent:
		return locales.GotoAgents()
	case gotoSession:
		return locales.GotoSessions()
	case gotoWorkspace:
		return locales.GotoWorkspaces()
	}
	return locales.GotoPanes()
}

func (a *App) gotoNewName(rows []gotoRow) (string, bool) {
	kind, only, q := gotoParse(a.go2.query)
	if !only || kind != gotoSession || q == "" || len(rows) > 0 {
		return "", false
	}
	return q, true
}

func (a *App) gotoStep(rows []gotoRow, d int) {
	if len(rows) == 0 {
		return
	}
	i := a.go2.index
	for range len(rows) {
		i = (i + d + len(rows)) % len(rows)
		if !rows[i].head {
			break
		}
	}
	a.go2.index, a.go2.reveal, a.go2.closing = i, true, ""
}

func (a *App) gotoGo(r gotoRow) {
	a.go2.open = false
	s := a.session(r.sid)
	if s == nil {
		return
	}
	switch r.kind {
	case gotoSession:
		delete(a.prefs.Collapsed, s.Project)
		a.selectSession(r.sid)
	case gotoWorkspace:
		if a.selected != r.sid {
			delete(a.prefs.Collapsed, s.Project)
			a.selectSession(r.sid)
		}
		a.showWorkspace(a.session(r.sid), r.ws)
	default:
		a.jumpToPane(r.sid, r.pane.ID)
	}
	a.focusTerminal()
}

func (a *App) gotoRename(r gotoRow) {
	s := a.session(r.sid)
	if s == nil {
		return
	}
	sid := s.ID
	switch r.kind {
	case gotoSession:
		a.go2.open = false
		a.openPrompt(&promptState{open: true, title: locales.GotoRenameSession(), value: s.DisplayName(a.set.SessionName),
			selected: true, run: func(name string) {
				if name = strings.TrimSpace(name); name != "" {
					a.call(sid, "rename", proto.RenameParams{ID: sid, Name: name}, nil)
				}
			}})
	case gotoWorkspace:
		a.go2.open = false
		n, cur := r.ws, ""
		for _, w := range s.Workspaces {
			if w.N == n {
				cur = w.Name
			}
		}
		a.openPrompt(&promptState{open: true, title: locales.PromptRenameWorkspace(itoa(n)), detail: locales.PromptRenameWorkspaceDetail(),
			value: cur, placeholder: itoa(n), run: func(name string) {
				a.call(sid, "workspace.rename", proto.NameWorkspaceParams{Session: sid, Workspace: n, Name: name}, nil)
			}})
	}
}

func (a *App) gotoClose(r gotoRow) {
	if r.kind != gotoSession {
		return
	}
	if a.go2.closing != r.sid {
		a.go2.closing = r.sid
		return
	}
	a.go2.closing = ""
	a.closeSession(r.sid, false)
}

func (a *App) gotoView(c *ui.Context, pal *palette) {
	if !a.go2.open {
		return
	}
	rows := a.gotoRows()
	if n := len(rows); n == 0 {
		a.go2.index = 0
	} else {
		a.go2.index = min(max(a.go2.index, 0), n-1)
		if rows[a.go2.index].head {
			a.go2.index = gotoNextItem(rows, a.go2.index)
		}
	}
	var chosen *gotoRow
	var create string
	ww, wh := c.Size()
	width := min(float32(gotoW), ww-2*sp4)
	label := locales.GotoLabel()
	ui.DialogBase(c.Key("goto"), &a.go2.open, func(backdrop, panel ui.Element) {
		dialogMotion(backdrop, panel, pal.overlay)
		backdrop.Justify(ui.Start).Padding(max(wh*0.12, 40), 0, 0, 0)
		floating(panel.Width(width).MaxHeight(min(520, wh*0.72)).Radius(rSheet).Background(pal.popover), pal).Clip().Label(label)
		ui.Row(c).Height(44).Shrink(0).Padding(0, sp4).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, searchIcon).Size(16, 16).TextColor(pal.textMuted).Shrink(0)
			in := ui.TextInputBase(c.Key("q"), &a.go2.query).Grow(1).MinWidth(0).FontSize(fsProse).Placeholder(locales.GotoPlaceholder()).AutoFocus().Label(locales.GotoPlaceholder())
			if in.Changed() {
				rows = a.gotoRows()
				a.go2.index, a.go2.reveal, a.go2.closing = gotoNextItem(rows, 0), true, ""
			}
			switch {
			case c.Shortcut(0, ui.KeyDown) || c.Shortcut(ui.Ctrl, ui.KeyN):
				a.gotoStep(rows, 1)
			case c.Shortcut(0, ui.KeyUp) || c.Shortcut(ui.Ctrl, ui.KeyP):
				a.gotoStep(rows, -1)
			}
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != ui.Ctrl || k.Key != ui.KeyR && k.Key != ui.KeyD {
					return false
				}
				a.go2.key = k.Key
				a.win.Invalidate()
				return true
			})
			if k := a.go2.key; k != 0 {
				a.go2.key = 0
				if len(rows) > 0 && !rows[a.go2.index].head {
					r := rows[a.go2.index]
					if k == ui.KeyR {
						a.defer_(func() { a.gotoRename(r) })
					} else {
						a.gotoClose(r)
					}
				}
			}
			if in.Submitted() || c.Shortcut(0, ui.KeyEnter) {
				if name, ok := a.gotoNewName(rows); ok {
					create = name
				} else if len(rows) > 0 && !rows[a.go2.index].head {
					r := rows[a.go2.index]
					chosen = &r
				}
			}
		})
		ui.Box(c).Height(1).Shrink(0).Background(pal.divider)
		if len(rows) == 0 {
			none := locales.GotoNone()
			if name, ok := a.gotoNewName(rows); ok {
				none = locales.GotoMakeSession(name)
			}
			ui.Text(c, none).FontSize(fsBody).TextColor(pal.textFaint).Padding(18, 18).MaxLines(2)
		} else {
			ls := &a.go2.list
			if a.go2.reveal {
				ls.ScrollIntoView(a.go2.index)
				a.go2.reveal = false
			}
			ui.List(c.Key("rows"), ls, len(rows), func(i int) {
				if r := a.gotoListRow(c, pal, rows, i); r != nil {
					chosen = r
				}
			}).Grow(1).MinHeight(0).Padding(6, 6, 6, 6)
		}
		ui.Box(c).Height(1).Shrink(0).Background(pal.divider)
		a.gotoFoot(c, pal, rows)
	})
	switch {
	case chosen != nil:
		r := *chosen
		a.defer_(func() { a.gotoGo(r) })
	case create != "":
		name := create
		a.go2.open = false
		a.defer_(func() { a.gotoMake(name) })
	case !a.go2.open:
		a.focusTerminal()
	}
}

func (a *App) gotoMake(name string) { a.newNamedSession(a.selectedHost(), "", name) }

func (a *App) gotoListRow(c *ui.Context, pal *palette, rows []gotoRow, i int) *gotoRow {
	r := rows[i]
	if r.head {
		ui.Row(c.Key(i)).Height(28).Padding(8, 10, 0, 10).Gap(6).AlignItems(ui.Center).Children(func() {
			oneLine(c, r.title, fsSmall, wMedium).TextColor(pal.textMuted)
			oneLine(c, r.trail, fsSmall, 0).TextColor(pal.textFaint)
		})
		return nil
	}
	row := ui.Row(c.Key(i)).Height(hRow+4).Padding(0, 10).Gap(10).AlignItems(ui.Center).Radius(rRow).Label(gotoKindName(r.kind) + ": " + r.title)
	switch {
	case i == a.go2.index:
		row.Background(pal.rowSelected)
	case row.Hovered():
		row.Background(pal.rowHover)
	}
	var chosen *gotoRow
	if row.Clicked() {
		if i == a.go2.index || row.DoubleClicked() {
			chosen = &r
		}
		a.go2.index, a.go2.closing = i, ""
	}
	row.Children(func() {
		switch r.kind {
		case gotoAgent, gotoPane:
			a.paneIcon(c, pal, r.pane, 14)
		case gotoSession:
			statusIcon(c, pal, r.status, false, 14)
		default:
			ui.Icon(c, splitRightIcon).Size(14, 14).TextColor(pal.textFaint).Shrink(0)
		}
		ui.RichText(c, paletteSpans(r.title, r.hits, pal)...).FontSize(fsBody).FontWeight(wMedium).TextColor(pal.text).
			SingleLine().Ellipsis("…").Shrink(1).MinWidth(48)
		oneLine(c, r.detail, fsSmall, 0).TextColor(pal.textMuted).Shrink(3).MinWidth(0)
		ui.Spacer(c)
		switch {
		case a.go2.closing != "" && a.go2.closing == r.sid && r.kind == gotoSession && i == a.go2.index:
			oneLine(c, locales.GotoCloseAgain(glyphs("Ctrl+D")), fsSmall, wMedium).TextColor(pal.dangerText).Shrink(0)
		case r.current:
			oneLine(c, locales.GotoCurrent(), fsSmall, 0).TextColor(pal.textFaint).Shrink(0)
		case r.kind == gotoAgent && r.trail != "":
			col := pal.textMuted
			switch r.status {
			case proto.Waiting:
				col = pal.attnText
			case proto.Failed:
				col = pal.dangerText
			}
			oneLine(c, r.trail, fsSmall, wMedium).TextColor(col).Shrink(0)
		case r.trail != "":
			oneLine(c, r.trail, fsSmall, 0).TextColor(pal.textFaint).Shrink(0)
		}
	})
	return chosen
}

func (a *App) gotoFoot(c *ui.Context, pal *palette, rows []gotoRow) {
	ui.Row(c.Key("foot")).Height(34).Shrink(0).Padding(0, sp4).Gap(sp3).AlignItems(ui.Center).Children(func() {
		hint := func(keys, what string) {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
				kbd(c, pal, keys)
				oneLine(c, what, fsSmall, 0).TextColor(pal.textFaint)
			})
		}
		hint("↵", locales.GotoHintGo())
		hint("@ # !", locales.GotoHintFilter())
		if len(rows) > 0 {
			switch rows[a.go2.index].kind {
			case gotoSession:
				hint(glyphs("Ctrl+R"), locales.GotoHintRename())
				hint(glyphs("Ctrl+D"), locales.GotoHintClose())
			case gotoWorkspace:
				hint(glyphs("Ctrl+R"), locales.GotoHintRename())
			}
		}
	})
}

func gotoIsAgent(p *proto.Pane) bool {
	switch p.AgentState {
	case "", "none", "unknown":
		return p.Agent != ""
	}
	return true
}
