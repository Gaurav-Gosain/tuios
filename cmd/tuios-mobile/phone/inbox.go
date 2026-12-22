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
			if len(a.snap.Machines) > 0 && s.IconButton(c.Key("search"), "search", "Search", 44, true).Clicked() {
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
			if b.Count() == 0 && len(b.Working) == 0 {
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
			a.rows(c, s, "Working", b.Working)
			a.rows(c, s, "Failed", b.Failed)
			a.rows(c, s, "Snoozed", b.Snoozed)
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
	ui.ButtonBase(c.Key("filter")).Row().Gap(6).AlignItems(ui.Center).Padding(8, 4).Label("Machine: " + label).Shrink(1).Children(func() {
		if one && !ms[0].Up() {
			ui.Box(c).Size(8, 8).Radius(4).Background(s.Err)
		}
		s.Txt(c, label, fontNav, s.Text2).SingleLine().Ellipsis("...").Shrink(1)
		Icon(c, "chevron-down", 16, s.Text2)
	}).PopoverMenuButton(func(m *ui.Menu) {
		if one {
			if m.Item("Open " + ms[0].Name).Chosen() {
				a.tab = TabMachines
				a.Open(Route{Kind: routeMachine, Machine: ms[0].Name, Title: ms[0].Name}, true)
			}
			if m.Item("Pair another machine").Chosen() {
				a.tab = TabMachines
				a.Open(Route{Kind: routePair}, true)
			}
			return
		}
		if m.Item("All machines").Chosen() {
			a.filter = ""
		}
		for _, mc := range ms {
			if m.Item(mc.Name).Chosen() {
				a.filter = mc.Name
			}
		}
	})
}

func (a *App) searchBar(c *ui.Context, s *Style, hint string) {
	ui.Row(c.Key("searchbar")).Padding(16, appui.PhoneMargin, 8, appui.PhoneMargin).Gap(12).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c).Height(44).Radius(22).Background(s.Well).Padding(0, 6, 0, 14).Gap(8).AlignItems(ui.Center).Grow(1).Basis(0).Children(func() {
			Icon(c, "search", 18, s.Text3)
			in := ui.TextInput(c.Key("query"), &a.query).Placeholder(hint).PlaceholderColor(s.Text3).Padding(0).
				Font(UIFont).FontSize(16).TextColor(s.Text).Background(ui.Color{}).Border(0, ui.Color{}).
				ReturnKey(ui.ReturnSearch).Grow(1).Basis(0)
			if a.focusSearch {
				a.focusSearch = false
				in.Focus()
			}
			if a.query != "" {
				clr := ui.ButtonBase(c.Key("clear")).Size(32, 32).Radius(16).Center().Label("Clear the search").Children(func() {
					Icon(c, "x", 16, s.Text2)
				})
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
		s.Txt(c, "Nothing needs you.", fontEmpty, s.Text).LetterSpacing(-0.75).Wrap()
		s.Txt(c, "New questions from your agents show here.", s.Type.RowLine, s.Text2).Wrap()
	})
}

func (a *App) decisionCard(c *ui.Context, s *Style, r Row, of int) {
	title, cmd := Decision(r.Item)
	card := ui.Column(c.Key("card-"+r.Key())).Padding(20).Gap(12).Radius(appui.CardRadius).Background(s.Raised).Margin(8, 0, 8, 0)
	if s.Dark {
		card.Border(1, s.Line2)
	} else {
		card.Shadow(0, 8, 28, -6, ui.RGBA(20, 20, 30, 0.14)).Border(1, s.Line)
	}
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
		ui.Row(c).Gap(12).Padding(4, 0, 0, 0).Children(func() {
			if s.Pill(c.Key("deny"), "Deny", btnSecondary, 48).Grow(1).Basis(0).Clicked() {
				a.deny(r, "")
			}
			allow := "Allow"
			if reviewFirst(r.Item) {
				allow = "Review"
			}
			if s.Pill(c.Key("allow"), allow, btnPrimary, 48).Grow(1).Basis(0).Clicked() {
				if reviewFirst(r.Item) {
					a.OpenItem(r)
				} else {
					a.approve(r, false)
				}
			}
		})
	})
	if card.Clicked() {
		a.OpenItem(r)
	}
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
	for _, r := range rows {
		a.row(c, s, r)
	}
}

func (a *App) row(c *ui.Context, s *Style, r Row) {
	working := r.State == dc.AgentWorking && r.Item == nil
	age := Age(a.now(), r.Since, working)
	sel := false
	if t := a.top(); t != nil && a.lay.Regions > 1 && t.Machine == r.Machine && t.Window != "" && t.Window == r.Window() && t.Session == r.Session() {
		sel = true
	}
	dot := s.StateColor(r.State, r.Item)
	if r.Item != nil && r.Item.SnoozedUntil != 0 {
		dot = nil
	}
	el := ui.Row(c.Key("row-"+r.Key())).Gap(12).Padding(12, 0, 0, 0).AlignItems(ui.Start).Children(func() {
		s.Tile(c, r.Harness(), appui.PhoneTile, dot, s.Ground)
		ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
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
			ui.Box(c).Height(12)
			if !sel {
				s.Hairline(c, 0)
			}
		})
	})
	if sel {
		el.Background(s.Sel).Radius(appui.PhoneSelRadius).Margin(0, -12).Padding(12, 12, 0, 12)
		if !s.Dark {
			el.Shadow(0, 4, 14, -4, ui.RGBA(20, 20, 30, 0.10))
		}
	}
	if el.Clicked() {
		a.openRow(r)
	}
	if el.LongPressed() || el.RightClicked() {
		a.rowMenu(r)
	}
	if dx, _, ended := el.DragEnded(); ended && r.Item != nil && appui.Answerable(r.Item) && !reviewFirst(r.Item) {
		switch a.gesture(gestureForSwipe(dx)) {
		case actionInboxAllow:
			a.approve(r, false)
		case actionInboxDismiss:
			a.deny(r, "")
		}
	}
}

func gestureForSwipe(dx float32) string {
	switch {
	case dx > 96:
		return GestureSwipeRight
	case dx < -96:
		return GestureSwipeLeft
	}
	return ""
}

func (a *App) rowMenu(r Row) {
	a.OpenItem(r)
}

func (a *App) openRow(r Row) {
	if r.Item != nil && r.Item.SnoozedUntil != 0 {
		a.OpenItem(r)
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

func (a *App) approve(r Row, always bool) {
	if r.Item == nil {
		return
	}
	it := *r.Item
	a.sheet = nil
	go func() {
		if err := a.B.Approve(r.Machine, it, always); err != nil {
			a.Toast("Not sent: " + err.Error())
			return
		}
		a.Toast("Allowed " + r.Name())
		a.B.Refresh()
	}()
}

func (a *App) deny(r Row, msg string) {
	if r.Item == nil {
		return
	}
	it := *r.Item
	a.sheet = nil
	go func() {
		if err := a.B.Deny(r.Machine, it, msg); err != nil {
			a.Toast("Not sent: " + err.Error())
			return
		}
		a.Toast("Denied " + r.Name())
		a.B.Refresh()
	}()
}

func (a *App) reply(r Row, text string) {
	text = strings.TrimSpace(text)
	if text == "" || r.Agent == nil {
		return
	}
	ag := *r.Agent
	go func() {
		if err := a.B.Reply(r.Machine, ag, text); err != nil {
			a.Toast("Not sent: " + err.Error())
			a.pending <- func() { a.returnDraft(talkRoute(r), text) }
			return
		}
		a.Toast("Sent to " + r.Name())
	}()
}

func (a *App) approveSheet(c *ui.Context, s *Style, r Row) {
	ui.Overlay(c, func() {
		w, h := c.Size()
		scrim := ui.Box(c.Key("scrim")).Absolute().Left(0).Top(0).Size(w, h).Background(s.Scrim)
		if scrim.Clicked() {
			a.sheet = nil
		}
		sw := min(w, 560)
		_, _, bottom, _ := c.SafeArea()
		sheet := ui.Column(c.Key("sheet")).Absolute().Left((w-sw)/2).Bottom(0).Width(sw).MaxHeight(h-48).
			Padding(10, 24, 24+bottom, 24).Gap(16).Background(s.Sheet).Radius(appui.SheetRadius, appui.SheetRadius, 0, 0)
		if !s.Dark {
			sheet.Shadow(0, -8, 40, -8, ui.RGBA(20, 20, 30, 0.18))
		} else {
			sheet.Border(1, s.Line)
		}
		if _, dy, ended := sheet.DragEnded(); ended && dy > 120 {
			a.sheet = nil
		}
		sheet.Children(func() {
			ui.Row(c).Justify(ui.Center).Children(func() {
				ui.Box(c).Size(36, 5).Radius(2.5).Background(s.Line2)
			})
			title, cmd := Decision(r.Item)
			kind := ""
			if r.Item != nil {
				kind = r.Item.Kind
			}
			if kind != dc.AttentionApproval {
				title = questionTitle(r)
			}
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				s.Tile(c, r.Harness(), 28, nil, s.Sheet)
				ui.Column(c).Grow(1).Basis(0).Children(func() {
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
			s.Txt(c, title, fontSheetT, s.Text).LetterSpacing(-0.5).Wrap()
			if line := sheetLine(r); line != "" {
				s.Txt(c, line, appui.Font{Size: 16, Line: 22, Weight: 400}, s.Text2).Wrap()
			}
			if r.Item != nil && r.Item.SnoozedUntil != 0 {
				s.Txt(c, snoozedWords(a.now(), r.Item.SnoozedUntil)+".", appui.Font{Size: 16, Line: 22, Weight: 400}, s.Text2).Wrap()
			}
			if cmd != "" && strings.TrimSpace(cmd) != strings.TrimSpace(title) {
				ui.Box(c).Padding(14, 16).Radius(16).Background(s.Well).Children(func() {
					s.Mono(c, cmd, s.Type.Command, s.Text).Wrap()
				})
			}
			if r.Item != nil && appui.Answerable(r.Item) {
				a.sheetButtons(c, s, r)
			} else if why := a.Ended(r); why != "" {
				s.Txt(c, why, s.Type.RowLine, s.Text2).Wrap()
				if r.Window() != "" && s.Pill(c.Key("open"), "Open the pane", btnSecondary, 48).Clicked() {
					a.sheet = nil
					a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), r.Harness())
				}
			}
			a.sheetActions(c, s, r)
			a.sheetReply(c, s, r)
		})
	})
}

func (a *App) sheetButtons(c *ui.Context, s *Style, r Row) {
	it := r.Item
	ui.Column(c).Gap(12).Children(func() {
		label := "Allow once"
		armed := a.riskyArm == it.ID
		if risky(it) {
			if armed {
				label = "Press again to allow"
			}
			s.Txt(c, "This action matches a risk rule: "+strings.Join(it.Risk, ", ")+".", s.Type.Meta, s.Err).Wrap()
		}
		if s.Pill(c.Key("once"), label, btnPrimary, 52).Clicked() {
			if risky(it) && !armed {
				a.riskyArm = it.ID
			} else {
				a.riskyArm = ""
				a.approve(r, false)
			}
		}
		if slices.Contains(it.Options, dc.DecideAlways) && len(it.AlwaysScope) > 0 && !risky(it) {
			if s.Pill(c.Key("always"), "Always allow "+alwaysWords(it.AlwaysScope[0])+" here", btnSecondary, 52).Clicked() {
				a.approve(r, true)
			}
		}
		if s.Pill(c.Key("deny"), "Deny", btnDanger, 44).Clicked() {
			a.deny(r, "")
		}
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

func (a *App) sheetReply(c *ui.Context, s *Style, r Row) {
	d := a.draft("sheet-" + r.Key())
	ph := "Reply to " + r.Name()
	if r.Item != nil && appui.Answerable(r.Item) {
		ph = "Tell " + r.Name() + " what to do instead"
	}
	ui.Row(c).Height(52).Radius(26).Background(s.Well).Padding(0, 6, 0, 20).AlignItems(ui.Center).Gap(8).Children(func() {
		in := ui.TextInput(c.Key("reply"), d).Placeholder(ph).PlaceholderColor(s.Text3).Padding(0).Font(UIFont).FontSize(16).
			TextColor(s.Text).Background(ui.Color{}).Border(0, ui.Color{}).Autocorrect(true).ReturnKey(ui.ReturnSend).Grow(1).Basis(0)
		send := ui.ButtonBase(c.Key("send")).Size(40, 40).Radius(20).Background(s.Fill2).Center().Label("Send").Children(func() {
			Icon(c, "arrow-up", 20, s.Text2)
		}).Clicked()
		if (in.Submitted() || send) && strings.TrimSpace(*d) != "" {
			text := *d
			*d = ""
			if r.Item != nil && appui.Answerable(r.Item) {
				a.deny(r, text)
			} else {
				a.sheet = nil
				a.reply(r, text)
			}
		}
	})
}

func questionTitle(r Row) string {
	if r.Item == nil {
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
