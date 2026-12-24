package phone

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) inbox(c *ui.Context, s *Style, compact bool) {
	b := a.inboxNow(a.filter).Search(a.query)
	if a.searching {
		a.searchBar(c, s, "Search the Inbox")
	} else {
		a.screenTitle(c, s, "Inbox", func() {
			a.machineFilter(c, s)
			if len(a.snap.Machines) > 0 && s.IconButton(c.Key("search"), "search", "Search", 48, true).Clicked() {
				a.searching, a.focusSearch = true, true
			}
		})
	}
	refresh := ui.Local(ui.Box(c), "refresh", func() ui.RefreshState { return ui.RefreshState{} })
	sc := ui.Scroll(c.Key("inbox")).Grow(1).Basis(0)
	if sc.PullToRefresh(refresh) {
		a.B.Refresh()
		refresh.Refreshing = false
	}
	sc.Children(func() {
		ui.Column(c).Padding(8, appui.PhoneMargin, 24, appui.PhoneMargin).Children(func() {
			if len(a.snap.Machines) == 0 {
				a.noMachines(c, s)
				return
			}
			if b.Count() == 0 && len(b.Working) == 0 && len(a.out.all()) == 0 {
				if strings.TrimSpace(a.query) != "" {
					a.noResults(c, s)
				} else {
					a.allClear(c, s)
				}
			}
			if compact {
				label := "Needs you"
				if d := b.Decision; d != nil {
					a.decisionCard(c, s, *d, b.Approvals)
					label = "Also waiting"
				}
				a.rows(c, s, label, b.Waiting)
			} else {
				var need []Row
				if b.Decision != nil {
					need = append(need, *b.Decision)
				}
				a.rows(c, s, "Needs you", append(need, b.Waiting...))
			}
			a.unsentSection(c, s)
			a.rows(c, s, "Working", b.Working)
			a.rows(c, s, "Failed", b.Failed)
			a.rows(c, s, "Snoozed", b.Snoozed)
			a.downMachines(c, s)
		})
	})
}

func (a *App) machineFilter(c *ui.Context, s *Style) {
	ms := a.snap.Machines
	if len(ms) == 0 {
		return
	}
	if a.filter != "" && !slices.ContainsFunc(ms, func(m Machine) bool { return m.Name == a.filter }) {
		a.filter = ""
	}
	label := "All machines"
	if a.filter != "" {
		label = a.filter
	}
	one := len(ms) == 1
	if one {
		label = ms[0].Name
	}
	shown := label
	if !one && a.filter == "" && a.lay.Regions > 1 && a.lay.List < narrowList {
		shown = "All"
	}
	look := func(b ui.Element) {
		b.MinHeight(48).Row().Gap(6).AlignItems(ui.Center).Padding(8, 8).Radius(24).Label("Machine: " + label).Shrink(1).Children(func() {
			if one && !ms[0].Up() {
				ui.Box(c).Size(8, 8).Radius(4).Background(s.Err)
			}
			s.Txt(c, shown, fontNav, s.Text2).SingleLine().Ellipsis("...").Shrink(1)
			Icon(c, "chevron-down", 16, s.Text2)
		})
		if b.Pressed() {
			b.Background(s.Fill)
		}
	}
	a.menuButton(c, s, "filter", look, func() menuSpec {
		if one {
			return menuSpec{title: ms[0].Name, items: []menuItem{
				{icon: "laptop", label: "Open " + ms[0].Name, run: func() {
					a.tab = TabMachines
					a.Open(Route{Kind: routeMachine, Machine: ms[0].Name, Title: ms[0].Name}, true)
				}},
				{icon: "plus", label: "Pair another machine", run: func() {
					a.tab = TabMachines
					a.Open(Route{Kind: routePair}, true)
				}},
			}}
		}
		spec := menuSpec{title: "Show agents on", choice: true, items: []menuItem{
			{icon: "server", label: "All machines", checked: a.filter == "", run: func() { a.filter = "" }},
		}}
		for _, mc := range ms {
			spec.items = append(spec.items, menuItem{icon: "laptop", label: mc.Name, checked: a.filter == mc.Name, run: func() { a.filter = mc.Name }})
		}
		return spec
	})
}

const narrowList = 340

func (a *App) searchBar(c *ui.Context, s *Style, hint string) {
	ui.Row(c.Key("searchbar")).Padding(16, appui.PhoneMargin, 8, appui.PhoneMargin).Gap(12).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c).Height(48).Radius(24).Background(s.Well).Padding(0, 0, 0, 14).Gap(8).AlignItems(ui.Center).Grow(1).Basis(0).Children(func() {
			Icon(c, "search", 18, s.Text3)
			in := ui.TextInput(c.Key("query"), &a.query).Placeholder(hint).PlaceholderColor(s.Text3).Padding(0).
				Font(UIFont).FontSize(16).TextColor(s.Text).Background(ui.Color{}).Border(0, ui.Color{}).
				ReturnKey(ui.ReturnSearch).Grow(1).Basis(0)
			if a.focusSearch {
				a.focusSearch = false
				in.Focus()
			}
			if a.query != "" {
				clr := ui.ButtonBase(c.Key("clear")).Size(48, 48).Radius(24).Center().Label("Clear the search").Children(func() {
					Icon(c, "x", 16, s.Text2)
				})
				s.press(clr)
				if clr.Clicked() {
					a.query, a.focusSearch = "", true
				}
			}
		})
		if ui.ButtonBase(c.Key("cancel")).Padding(8, 4).Label("Cancel").Children(func() {
			s.Txt(c, "Cancel", fontNav, s.Text)
		}).Clicked() {
			a.endSearch()
		}
	})
}

func (a *App) endSearch() {
	a.searching, a.query = false, ""
}

func (a *App) noResults(c *ui.Context, s *Style) {
	ui.Column(c).Padding(48, 0, 8, 0).Gap(8).Children(func() {
		s.Txt(c, "No match for "+strings.TrimSpace(a.query)+".", fontEmpty, s.Text).LetterSpacing(-0.75).Wrap()
		s.Txt(c, "Search finds agents by name, session, machine, harness and question.", s.Type.RowLine, s.Text2).Wrap()
	})
}

func (a *App) noMachines(c *ui.Context, s *Style) {
	ui.Column(c).Padding(48, 0, 0, 0).Gap(12).Children(func() {
		s.Txt(c, "Pair a machine to see its agents.", fontEmpty, s.Text).LetterSpacing(-0.75).Wrap()
		s.Txt(c, "Run tuios pair on the machine, then scan the code.", s.Type.RowLine, s.Text2).Wrap()
		ui.Row(c).Padding(12, 0, 0, 0).Gap(12).Wrap().Children(func() {
			if s.Pill(c.Key("pair"), "Pair a machine", btnPrimary, 48).Clicked() {
				a.tab = TabMachines
				a.Open(Route{Kind: routePair}, true)
			}
			if s.Pill(c.Key("addr"), "Type an address", btnSecondary, 48).Clicked() {
				a.tab = TabMachines
				a.Open(Route{Kind: routeAdd}, true)
			}
		})
	})
}

func (a *App) allClear(c *ui.Context, s *Style) {
	ui.Column(c).Padding(48, 0, 8, 0).Gap(8).Children(func() {
		title, hint := "Nothing needs you.", "New questions from your agents show here."
		for _, m := range a.snap.Machines {
			if !m.Up() && (a.filter == "" || a.filter == m.Name) {
				title, hint = "The Inbox may be incomplete.", "Open Machines to check the connection."
				break
			}
		}
		s.Txt(c, title, fontEmpty, s.Text).LetterSpacing(-0.75).Wrap()
		s.Txt(c, hint, s.Type.RowLine, s.Text2).Wrap()
	})
}

func (s *Style) card(c *ui.Context) ui.Element {
	card := ui.Column(c).Background(s.Raised)
	if s.Dark {
		return card.Border(1, s.Line2)
	}
	return card.Shadow(0, 8, 28, -6, ui.RGBA(20, 20, 30, 0.14)).Border(1, s.Line)
}

func (a *App) decisionCard(c *ui.Context, s *Style, r Row, of int) {
	title, cmd := Decision(r.Item)
	v := a.askOf(r)
	armed, swapped := a.surface(c, "card", askSig(r))
	card := s.card(c.Key("card-"+r.Key())).Padding(20).Gap(12).Radius(appui.CardRadius).Margin(8, 0, 8, 0)
	card.Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			s.Tile(c, r.Harness(), 24, nil, s.Raised)
			s.Txt(c, r.Name(), s.Type.RowName, s.Text).SingleLine().Ellipsis("...").Shrink(1)
			s.Txt(c, onWord(r.Session(), r.Machine), s.Type.RowLine, s.Text3).SingleLine().Ellipsis("...").Grow(1).Basis(0)
			if of > 1 {
				s.Txt(c, "1 of "+itoa(of), s.Type.Meta, s.Text3).FontFeatures("tnum")
			}
		})
		s.Txt(c, title, fontCardT, s.Text).LetterSpacing(-0.3)
		if cmd != "" {
			s.Mono(c, cmd, appui.Font{Size: 13.5, Line: 20, Weight: 400}, s.Text2).Wrap().MaxLines(cardLines)
		}
		a.askState(c, s, r, v, swapped)
		a.quickAnswers(c, s, r, v, armed, true)
	})
	if card.Clicked() {
		a.review(r)
	}
}

func (a *App) quickAnswers(c *ui.Context, s *Style, r Row, v *askView, armed, wide bool) {
	m := a.machineOf(r.Machine)
	off := !armed || v.flying != "" || v.done != "" || m == nil || !m.Up()
	w, _ := c.Size()
	tall := wide && w < largeTextWidth && appui.Answerable(r.Item)
	pill := func(id, label string, kind int, run func()) {
		if v.flying == id {
			label = "Sending"
		}
		b := s.Pill(c.Key(v.sig+id), label, kind, 48).Disabled(off).DimDisabled(armed && v.flying != id)
		if wide && !tall {
			b.Grow(1).Basis(0)
		}
		s.press(b)
		if b.Clicked() && !off {
			run()
		}
	}
	if m != nil && len(a.grantOf(r.Machine, "respond").Missing) > 0 {
		off = false
		ui.Row(c.Key("answers")).Gap(12).Shrink(0).Children(func() {
			pill("allow", howToAllow, btnSecondary, func() { a.may(r.Machine, "respond") })
			pill("review", "Review", btnPrimary, func() { a.review(r) })
		})
		return
	}
	reject := func() { pill("deny", "Reject", btnSecondary, func() { a.deny(r) }) }
	first := func() {
		if !appui.Answerable(r.Item) || reviewFirst(r.Item) || a.reviewingWorker(r) {
			pill("review", "Review", btnPrimary, func() { a.review(r) })
			return
		}
		pill("once", "Allow once", btnPrimary, func() { a.allow(r) })
	}
	switch {
	case !appui.Answerable(r.Item):
		ui.Row(c.Key("answers")).Shrink(0).Children(first)
	case tall:
		ui.Column(c.Key("answers")).Gap(8).Shrink(0).Children(func() {
			first()
			reject()
		})
	default:
		ui.Row(c.Key("answers")).Gap(12).Shrink(0).Children(func() {
			reject()
			first()
		})
	}
}

func (a *App) allow(r Row) {
	a.decide(r, a.askOf(r), "once", dc.ApprovalReply{Decision: dc.DecideOnce}, "Allowed once for "+r.Name(), "")
}

func (a *App) deny(r Row) {
	a.decide(r, a.askOf(r), "deny", dc.ApprovalReply{Decision: dc.DecideDeny}, "Rejected the request from "+r.Name(), "")
}

const (
	cardLines = 6
	cardBytes = 140
)

func reviewFirst(it *dc.AttentionItem) bool {
	if it == nil {
		return false
	}
	_, cmd := Decision(it)
	cut := strings.HasSuffix(cmd, "\u2026")
	return risky(it) || cut || len(it.Summary) > cardBytes || strings.Count(cmd, "\n") > 1
}

func risky(it *dc.AttentionItem) bool { return it != nil && len(it.Risk) > 0 }

func onWord(session, machine string) string {
	switch {
	case session == "":
		return machine
	case machine == "":
		return session
	}
	return session + " on " + machine
}

func (a *App) rows(c *ui.Context, s *Style, label string, rows []Row) {
	if len(rows) == 0 {
		return
	}
	s.Section(c, label, len(rows))
	for i, r := range rows {
		a.row(c, s, r, i == len(rows)-1 || a.rowOpen(rows[i+1]))
	}
}

func (a *App) rowOpen(r Row) bool {
	t := a.top()
	return t != nil && a.lay.Regions > 1 && t.Machine == r.Machine && t.Window != "" && t.Window == r.Window() && t.Session == r.Session()
}

func (a *App) row(c *ui.Context, s *Style, r Row, last bool) {
	working := r.State == dc.AgentWorking && r.Item == nil
	age := Age(a.now(), r.Since, working)
	dot := s.StateColor(r.State, r.Item)
	if r.Item != nil && r.Item.SnoozedUntil != 0 {
		dot = nil
	}
	swipes := canSwipe(r) && a.connected(r.Machine)
	var el ui.Element
	ui.Box(c.Key("swipe-" + r.Key())).Children(func() {
		if swipes {
			a.swipeUnder(c, s, r)
		}
		el = a.rowFace(c, s, r, dot, age, last)
		if swipes {
			a.swipeRow(c, el, r)
		}
	})
	a.litRow(c, el, r)
	if el.Clicked() {
		a.openRow(r)
	}
	if el.LongPressed() || el.RightClicked() {
		a.rowMenu(r)
	}
}

func (a *App) rowFace(c *ui.Context, s *Style, r Row, dot *ui.Color, age string, last bool) ui.Element {
	sel := a.rowOpen(r)
	el := s.listRow(c, ui.Row(c.Key("row-"+r.Key())), sel, last, func(under ui.Color) { s.Tile(c, r.Harness(), appui.PhoneTile, dot, under) }, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			s.Txt(c, r.Name(), s.Type.RowName, s.Text).SingleLine().Ellipsis("...").Shrink(1)
			s.Txt(c, meta(r.Session(), r.Machine), s.Type.RowLine, s.Text3).SingleLine().Ellipsis("...").Grow(1).Basis(0)
			if age != "" {
				s.Txt(c, age, appui.Font{Size: 14, Line: 21, Weight: 400}, s.Text3).FontFeatures("tnum")
			}
		})
		if line := r.Line(); line != "" {
			s.Txt(c, line, s.Type.RowLine, s.Text2).Wrap().MaxLines(2)
		}
		if why := a.Ended(r); why != "" {
			s.Txt(c, why, s.Type.Meta, s.Text3).Wrap()
		}
		if r.Item != nil && r.Item.SnoozedUntil != 0 {
			s.Txt(c, snoozedWords(a.now(), r.Item.SnoozedUntil), s.Type.Meta, s.Text3).Wrap()
		}
	})
	if a.swipe.key == r.Key() && a.swipe.at != 0 {
		top := s.Fill
		if sel {
			top = s.Sel
		}
		el.Background(over(top, s.Ground)).ZIndex(1)
	}
	return el
}

func (a *App) rowMenu(r Row) {
	a.OpenItem(r)
}

func (a *App) openRow(r Row) {
	if it := r.Item; it != nil && (it.SnoozedUntil != 0 || heldItem(it) && !appui.Answerable(it)) {
		a.OpenItem(r)
		return
	}
	if asksInPane(r.Item) && r.Harness() != "" {
		a.openTalk(talkRoute(r))
		return
	}
	if a.lay.Regions > 1 && r.Window() != "" {
		a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), r.Harness())
		return
	}
	if r.Item != nil && appui.Answerable(r.Item) {
		a.OpenItem(r)
		return
	}
	if r.Window() == "" {
		a.OpenItem(r)
		return
	}
	a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), r.Harness())
}

func (a *App) openPane(machine, session, window, title, harness string) {
	a.Open(Route{Kind: routePane, Machine: machine, Session: session, Window: window, Title: title, Harness: harness}, a.lay.Regions > 1)
}

func (a *App) connected(machine string) bool {
	m := a.machineOf(machine)
	return m != nil && m.Up()
}

const sheetShort = 560

func (a *App) approveSheet(c *ui.Context, s *Style, r Row) {
	v := a.askOf(r)
	asks := waitsForAnswer(r.Item)
	if asks {
		a.readAsk(c, r, v)
	}
	armed, swapped := a.surface(c, "sheet", askSig(r))
	worker := a.reviewingWorker(r)
	wantCommand := worker && appui.Answerable(r.Item)
	commandReady := v.held != nil && v.held.RequestID == r.Item.RequestID && strings.TrimSpace(v.held.Target) != ""
	if worker {
		m := a.machineOf(r.Machine)
		armed = armed && m != nil && m.State.Fresh() && m.State.Err == "" && (!wantCommand || commandReady)
	}
	w, h := c.Size()
	_, _, bottom, _ := c.SafeArea()
	short := h-bottom < sheetShort
	width := float32(sheetWidth)
	if short {
		width = min(w, 720)
	}
	a.sheetFrame(c, s, sheetSpec{key: "sheet", width: width, close: func() { a.sheet = nil }}, func(sw float32) {
		ui.Row(c).Gap(12).Padding(a.sheetGap(c), 24, 12, 24).AlignItems(ui.Center).Shrink(0).Children(func() {
			s.Tile(c, r.Harness(), 28, nil, s.Sheet)
			ui.Column(c).Grow(1).Basis(0).Children(func() {
				if worker {
					s.Txt(c, r.Name(), s.Type.RowName, s.Text).Wrap()
					s.Txt(c, r.Machine, s.Type.Meta, s.Text2).Wrap()
					return
				}
				s.Txt(c, r.Name(), s.Type.RowName, s.Text).SingleLine().Ellipsis("...")
				parts := []string{onWord(r.Session(), r.Machine)}
				if hn := harnessName(r.Harness()); hn != "" {
					parts = append(parts, hn)
				}
				if age := Age(a.now(), r.Since, false); age != "" {
					parts = append(parts, age)
				}
				s.Txt(c, strings.Join(parts, " · "), s.Type.Meta, s.Text2).SingleLine().Ellipsis("...")
			})
		})
		tail := func() {
			a.sheetReply(c, s, r, v)
			a.sheetActions(c, s, r)
		}
		ui.Scroll(c.Key("body-" + v.sig)).Shrink(1).Children(func() {
			ui.Column(c).Gap(14).Padding(4, 24, 16, 24).Children(func() {
				s.Txt(c, askTitle(r, v), fontSheetT, s.Text).LetterSpacing(-0.5).Wrap()
				if it := r.Item; it != nil && it.SnoozedUntil != 0 {
					s.Txt(c, snoozedWords(a.now(), it.SnoozedUntil)+".", s.Type.RowLine, s.Text2).Wrap()
				}
				a.askDetail(c, s, r, v)
				if why := a.Ended(r); why != "" {
					s.Txt(c, why, s.Type.RowLine, s.Text2).Wrap()
				}
				if short {
					tail()
				}
			})
		})
		s.Hairline(c, 0)
		ui.Column(c.Key("foot")).Gap(12).Padding(14, 24, 0, 24).Shrink(0).Children(func() {
			if asks {
				a.askState(c, s, r, v, swapped)
				if wantCommand && v.held != nil && !commandReady {
					s.Txt(c, "The command is unavailable. Check the pane.", s.Type.Meta, s.Need).Wrap()
				}
				a.askRow(c, s, r, v, armed, sw-48)
			} else if r.Window() != "" && r.Item != nil && r.Item.Host == "" {
				if s.Pill(c.Key("open"), "Open the pane", btnSecondary, 48).Clicked() {
					a.sheet = nil
					a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), r.Harness())
				}
			}
			if !short {
				tail()
			}
		})
	})
}

func alwaysWords(rule string) string {
	rule = strings.TrimSpace(rule)
	if i := strings.LastIndex(rule, ") in "); i >= 0 {
		rule = rule[:i+1]
	}
	if _, rest, ok := strings.Cut(rule, "("); ok {
		rule = strings.TrimSuffix(rest, ")")
		rule = strings.TrimSuffix(strings.TrimSuffix(rule, "*"), ":")
	}
	rule = strings.TrimSpace(rule)
	if r := []rune(rule); len(r) > 28 {
		rule = string(r[:28]) + "..."
	}
	return rule
}

func (a *App) sheetReply(c *ui.Context, s *Style, r Row, v *askView) {
	it := r.Item
	reason := heldItem(it) && !isAsk(it) && (it.Kind == dc.AttentionApproval || it.Kind == dc.AttentionPlan)
	if r.Window() == "" && !reason {
		return
	}
	key := "sheet-" + r.Key()
	d := a.draft(key)
	ans := a.answerable(r)
	if reason || ans != nil {
		if len(a.grantOf(r.Machine, "respond").Missing) > 0 {
			return
		}
	} else if right := messageRight(r.Harness()); a.lacks(c, s, r.Machine, right) {
		return
	}
	hint := "Message " + r.Name()
	w, _ := c.Size()
	switch {
	case reason:
		hint = "Reject and say why"
		if it.Kind == dc.AttentionPlan && w >= largeTextWidth {
			hint = "Keep planning and say why"
		}
	case ans != nil:
		hint = "Answer " + r.Name()
	}
	can := v.flying == "" && v.done == "" && (!reason || a.connected(r.Machine))
	id := ""
	if ans != nil {
		id = ans.id
	}
	a.messageBox(c.Key("reply-"+id), s, d, hint, can, Route{}, nil, func(text string) bool {
		text = strings.TrimSpace(text)
		switch {
		case reason:
			return a.decide(r, v, "reason", dc.ApprovalReply{Decision: dc.DecideDeny, Message: text}, "Rejected the request from "+r.Name(), key)
		case ans != nil:
			return a.press(r, v, answerText, dc.PromptAnswer{Action: answerText, Value: text, PromptID: ans.id}, "Answered "+r.Name(), text, key)
		}
		if !a.sendText(talkRoute(r), r.Agent, text) {
			return false
		}
		a.sheet = nil
		return true
	})
}

func questionTitle(r Row) string {
	if r.Item == nil {
		if r.State == dc.AgentErrored {
			return r.Name() + " stopped with an error"
		}
		return r.Name() + " needs you"
	}
	switch r.Item.Kind {
	case dc.AttentionErrored:
		return r.Name() + " stopped with an error"
	case dc.AttentionMail:
		return "Mail from " + r.Name()
	}
	if s := strings.TrimSpace(r.Item.Summary); s != "" {
		return s
	}
	return r.Name() + " needs you"
}

func sheetLine(r Row) string {
	if r.Agent != nil && r.Agent.Cwd != "" && r.Item != nil && r.Item.Kind == dc.AttentionApproval {
		return "Runs in " + shortPath(r.Agent.Cwd) + "."
	}
	return ""
}

func shortPath(p string) string {
	parts := strings.Split(strings.TrimRight(p, "/"), "/")
	if len(parts) > 3 {
		return ".../" + strings.Join(parts[len(parts)-2:], "/")
	}
	return p
}

func harnessName(h string) string {
	h = strings.ToLower(h)
	switch {
	case strings.Contains(h, "claude"):
		return "claude"
	case strings.Contains(h, "codex"):
		return "codex"
	case strings.Contains(h, "gemini"):
		return "gemini"
	}
	return h
}

func (a *App) inboxActions(c *ui.Context, s *Style, quiet bool) {
	b := a.inboxNow(a.filter)
	if b.Decision == nil && quiet {
		return
	}
	ui.Column(c).Padding(8, appui.PhoneMargin).Children(func() {
		if b.Decision != nil {
			a.decisionCard(c, s, *b.Decision, b.Approvals)
			return
		}
		a.allClear(c, s)
	})
}
