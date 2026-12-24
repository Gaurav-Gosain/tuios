package phone

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const groupTerminals = appui.GroupQuiet + 1

// AgentList groups agents by state and lists terminals last.
type AgentList [groupTerminals + 1][]Row

var groupNames = [...]string{appui.GroupNeeds: "Needs you", appui.GroupWorking: "Working", appui.GroupDone: "Done", appui.GroupQuiet: "Quiet", groupTerminals: "Terminals"}

// Count is how many agents the list has.
func (l AgentList) Count() int {
	n := 0
	for _, rows := range l {
		n += len(rows)
	}
	return n
}

// First is the row the list starts with, or nil.
func (l AgentList) First() *Row {
	for _, rows := range l[:groupTerminals] {
		if len(rows) > 0 {
			return &rows[0]
		}
	}
	return nil
}

// BuildAgents lists the agents of each machine the filter lets through
// (empty: all) that match q (Row.Match). Those that wait and those at work
// come the longest first, the others by their last change, the newest
// first. An agent that a paired machine sees on another paired machine
// shows once, under its own.
func BuildAgents(ms []Machine, filter, q string) AgentList {
	paired := map[string]bool{}
	for _, m := range ms {
		paired[m.Name] = true
	}
	var l AgentList
	for _, m := range ms {
		if filter != "" && m.Name != filter {
			continue
		}
		for i := range m.State.Agents {
			ag := m.State.Agents[i]
			if ag.Host != "" && paired[ag.Host] {
				continue
			}
			r := Row{Machine: m.Name, Agent: &ag, State: ag.State, Since: ag.StateAt, Item: itemOf(m.State.Items, ag)}
			if !r.Match(q) {
				continue
			}
			g := appui.GroupOf(ag, r.Item)
			if g == appui.GroupQuiet && ag.State == "none" && ag.Harness == "" && ag.Source == "" && r.Item == nil {
				g = groupTerminals
			}
			l[g] = append(l[g], r)
		}
	}
	for g := range l {
		slices.SortStableFunc(l[g], func(x, y Row) int {
			if appui.Group(g) <= appui.GroupWorking {
				return cmp64(x.Since, y.Since)
			}
			return cmp64(y.Since, x.Since)
		})
	}
	return l
}

func itemOf(items []dc.AttentionItem, ag dc.Agent) *dc.AttentionItem {
	var snoozed *dc.AttentionItem
	for i := range items {
		it := &items[i]
		if it.Session != ag.Session || it.Window != ag.Window || it.Host != ag.Host {
			continue
		}
		if appui.NeedsItem(it) && it.Kind != dc.AttentionMail {
			return it
		}
		if it.SnoozedUntil != 0 {
			snoozed = it
		}
	}
	return snoozed
}

func (a *App) agents(c *ui.Context, s *Style) {
	l := BuildAgents(a.snap.Machines, a.filter, a.query)
	if a.searching {
		a.searchBar(c, s, "Search agents")
	} else {
		a.screenTitle(c, s, "Agents", func() {
			a.machineFilter(c, s)
			if len(a.snap.Machines) > 0 && s.IconButton(c.Key("search"), "search", "Search", 48, true).Clicked() {
				a.searching, a.focusSearch = true, true
			}
		})
	}
	refresh := ui.Local(ui.Box(c), "refresh", func() ui.RefreshState { return ui.RefreshState{} })
	sc := ui.Scroll(c.Key("agents")).Grow(1).Basis(0)
	if sc.PullToRefresh(refresh) {
		a.B.Refresh()
		refresh.Refreshing = false
	}
	sc.Children(func() {
		ui.Column(c).Padding(0, appui.PhoneMargin, 24, appui.PhoneMargin).Children(func() {
			switch {
			case len(a.snap.Machines) == 0:
				a.noMachines(c, s)
				return
			case l.Count() == 0 && strings.TrimSpace(a.query) != "":
				a.noResults(c, s)
			case l.Count() == 0:
				a.noAgents(c, s)
			}
			shown := a.shownTalk()
			if leads := a.takeLeads(&l); len(leads) > 0 {
				s.Section(c.Key("leads"), "Leads", len(leads))
				for i, r := range leads {
					sel := shown != nil && shown.key() == talkRoute(r).key()
					a.agentRow(c, s, r, appui.GroupOf(*r.Agent, r.Item), sel, i == len(leads)-1, false)
				}
			}
			for g, rows := range l {
				if len(rows) == 0 {
					continue
				}
				s.Section(c.Key(groupNames[g]), groupNames[g], len(rows))
				at := slices.IndexFunc(rows, func(r Row) bool { return shown != nil && shown.key() == talkRoute(r).key() })
				for i, r := range rows {
					a.agentRow(c, s, r, appui.Group(g), i == at, i == len(rows)-1 || i+1 == at, false)
				}
			}
			a.downMachines(c, s)
		})
	})
}

func (a *App) noAgents(c *ui.Context, s *Style) {
	ui.Column(c).Padding(48, 0, 8, 0).Gap(8).Children(func() {
		title := "No agents yet."
		if a.filter != "" {
			title = "No agents on " + a.filter + "."
		}
		s.Txt(c, title, fontEmpty, s.Text).LetterSpacing(-0.75).Wrap()
		s.Txt(c, "Start an agent in a tuios pane. It shows here.", s.Type.RowLine, s.Text2).Wrap()
	})
}

func (a *App) downMachines(c *ui.Context, s *Style) {
	for _, m := range a.snap.Machines {
		if m.Up() || a.filter != "" && a.filter != m.Name {
			continue
		}
		words, dot := m.Name+" is not connected.", s.Err
		if m.Status.State == dc.TransportConnecting {
			words, dot = "Connecting to "+m.Name+".", s.Text3
		}
		if len(m.State.Agents) > 0 {
			words += " Its agents show as they were."
		}
		ui.Row(c.Key("down-"+m.Name)).Padding(20, 0, 0, 0).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(dot).Shrink(0)
			s.Txt(c, words, s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
		})
	}
}

func (a *App) agentRow(c *ui.Context, s *Style, r Row, g appui.Group, sel, last, worker bool) {
	review := worker && waitsForAnswer(r.Item)
	label := r.Name() + ", " + groupNames[g]
	if worker {
		label = "Open conversation with " + r.Name() + " on " + r.Machine
	}
	el := ui.Row(c.Key("agent-"+talkRoute(r).key())).Gap(12).Padding(12, 0, 0, 0).AlignItems(ui.Start).Label(label).Children(func() {
		s.Tile(c, r.Harness(), appui.PhoneTile, s.groupDot(r, g), s.Ground)
		ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				name := s.Txt(c, r.Name(), s.Type.RowName, s.Text).Grow(1).Basis(0)
				if worker {
					name.Wrap()
				} else {
					name.SingleLine().Ellipsis("...")
				}
				if age := Age(a.now(), r.Since, false); age != "" {
					s.Txt(c, age, appui.Font{Size: 14, Line: 21, Weight: 400}, s.Text3).FontFeatures("tnum")
				}
			})
			if task := r.Task(); task != "" {
				s.Txt(c, task, s.Type.RowLine, s.Text2).Wrap().MaxLines(2)
			}
			line := meta(r.Session(), r.Machine)
			if worker && r.Agent.LinkLead != nil && !r.Agent.LinkLead.Pinned {
				line += " · Unverified link"
			}
			sub := s.Txt(c, line, s.Type.Meta, s.Text3)
			if worker {
				sub.Wrap()
			} else {
				sub.SingleLine().Ellipsis("...")
			}
			ui.Box(c).Height(12)
			if !sel && !last && !review {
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
	if review {
		ui.Row(c.Key("review-"+r.Key())).Margin(0, 0, 12, 40).Children(func() {
			if s.Pill(c, "Review request", btnSecondary, 48).Clicked() {
				a.review(r)
			}
		})
		if !last {
			s.Hairline(c, 40)
		}
	}
	if el.Clicked() {
		if worker {
			a.Back()
			a.Open(talkRoute(r), false)
			return
		}
		if g == groupTerminals {
			a.openPane(r.Machine, r.Session(), r.Window(), r.Name(), "")
			return
		}
		a.openTalk(talkRoute(r))
	}
	if !worker && (el.LongPressed() || el.RightClicked()) && r.Item != nil {
		a.sheet = &r
	}
}

func (s *Style) groupDot(r Row, g appui.Group) *ui.Color {
	switch g {
	case appui.GroupNeeds:
		return s.StateColor(r.State, r.Item)
	case appui.GroupWorking:
		return &s.Work
	case appui.GroupDone:
		return &s.Ok
	}
	return nil
}

// Task is what the agent works on: the question or the error while it
// waits, else what it does now, else the prompt it got last.
func (r Row) Task() string {
	if r.Item != nil && r.Item.SnoozedUntil == 0 || r.State == dc.AgentErrored {
		if line := r.Line(); line != "" {
			return line
		}
	}
	if r.Agent == nil {
		return ""
	}
	prompt, _ := r.Agent.Meta["prompt"].(string)
	prompt = strings.Join(strings.Fields(prompt), " ")
	if r.State == dc.AgentWorking || prompt == "" {
		if m := strings.TrimSpace(r.Agent.Message); m != "" {
			return m
		}
	}
	return prompt
}

func talkRoute(r Row) Route {
	return Route{Kind: routeTalk, Machine: r.Machine, Session: r.Session(), Window: r.Window(), Title: r.Name(), Harness: r.Harness()}
}

func (a *App) openTalk(r Route) {
	a.lastTalk = &r
	a.Open(r, a.lay.Regions > 1)
}

// OpenAgent shows the conversation of the agent in a pane over the Agents
// list.
func (a *App) OpenAgent(machine, session, window string) {
	for _, m := range a.B.Snapshot().Machines {
		if m.Name != machine {
			continue
		}
		for i := range m.State.Agents {
			if ag := m.State.Agents[i]; ag.Session == session && ag.Window == window {
				a.SetTab(TabAgents)
				r := talkRoute(Row{Machine: machine, Agent: &ag})
				a.lastTalk, a.stack = &r, []Route{r}
				return
			}
		}
		if i := a.savedIndex(Route{Machine: machine, Session: session, Window: window}); i >= 0 && !m.State.Fresh() {
			a.SetTab(TabAgents)
			a.openTalk(a.savedTalks[i].route())
		}
	}
}

func (a *App) shownTalk() *Route {
	if a.lay.Regions < 2 || a.tab != TabAgents {
		return nil
	}
	if len(a.stack) > 0 {
		if r := a.top(); r.Kind == routeTalk {
			return r
		}
		if r := a.stack[0]; r.Kind == routeTalk {
			return &r
		}
		return nil
	}
	if r := a.lastTalk; r != nil {
		if ag, _ := a.agentOf(r.Machine, r.Session, r.Window); ag != nil {
			return r
		}
	}
	l := BuildAgents(a.snap.Machines, a.filter, a.query)
	if leads := a.takeLeads(&l); len(leads) > 0 {
		if len(leads) > 1 {
			return nil
		}
		t := talkRoute(leads[0])
		return &t
	}
	if r := l.First(); r != nil {
		t := talkRoute(*r)
		return &t
	}
	return nil
}

func (a *App) overTalk() bool {
	n := len(a.stack)
	if n > 1 && slices.Contains([]routeKind{routeTalk, routeThread, routeCheckpoints, routeCheckpoint, routeReview, routePreview, routePreviewPage}, a.stack[n-1].Kind) {
		return true
	}
	return n > 1 && a.stack[n-1].Kind == routePane && a.stack[n-2].Kind == routeTalk && a.stack[n-1].key() == a.stack[n-2].key()
}
