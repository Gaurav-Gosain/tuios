package phone

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type paneID struct{ machine, window string }

func (r Route) paneID() paneID { return paneID{strings.ToLower(r.Machine), r.Window} }

// directReports uses the daemon's immediate parent, never the root of a
// chain. A linked pane's session is local to the other daemon. Window IDs
// are unique on a machine, even when a session changes its name.
func directReports(ms []Machine) map[paneID]AgentList {
	reports := make(map[paneID]AgentList)
	// Most conversations have no lead. Avoid rebuilding the full list on
	// every scroll frame when there is no parent in the snapshot.
	linked := slices.ContainsFunc(ms, func(m Machine) bool {
		for i := range m.State.Agents {
			ag := &m.State.Agents[i]
			if ag.Parent != nil || ag.StartedBy != nil || ag.LinkLead != nil {
				return true
			}
		}
		return false
	})
	if !linked {
		return reports
	}
	for g, rows := range BuildAgents(ms, "", "") {
		if g == int(groupTerminals) {
			continue
		}
		for _, r := range rows {
			ag := r.Agent
			if ag.Host != "" || ag.Window == "" {
				continue
			}
			var lead paneID
			switch {
			case ag.LinkLead != nil:
				lead = paneID{strings.ToLower(ag.LinkLead.Machine), ag.LinkLead.Window}
			case ag.Parent != nil:
				if ag.Parent.Gone {
					continue
				}
				lead = paneID{strings.ToLower(r.Machine), ag.Parent.Window}
			case ag.StartedBy != nil:
				lead = paneID{strings.ToLower(r.Machine), ag.StartedBy.Window}
			default:
				continue
			}
			if lead.machine == "" || lead.window == "" || lead == talkRoute(r).paneID() {
				continue
			}
			l := reports[lead]
			l[g] = append(l[g], r)
			reports[lead] = l
		}
	}
	return reports
}

func (a *App) workers(r Route) AgentList {
	if a.reports == nil {
		a.reports = directReports(a.snap.Machines)
	}
	return a.reports[r.paneID()]
}

// Move leads to the top of Agents without duplicating the rows. The list's
// machine filter applies to the lead, never to its reports.
func (a *App) takeLeads(l *AgentList) []Row {
	var leads []Row
	for g, rows := range l[:groupTerminals] {
		l[g] = slices.DeleteFunc(rows, func(r Row) bool {
			if r.Agent.Host != "" || a.workers(talkRoute(r)).Count() == 0 {
				return false
			}
			leads = append(leads, r)
			return true
		})
	}
	return leads
}

func (a *App) workerAge(c *ui.Context, s *Style, r Route, l AgentList) {
	var oldest time.Time
	check := func(name string) {
		m := a.machineOf(name)
		if m == nil || (m.Up() && m.State.Fresh() && m.State.Err == "") {
			return
		}
		if at := m.State.Refreshed; !at.IsZero() && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	check(r.Machine)
	for _, rows := range l {
		for _, worker := range rows {
			check(worker.Machine)
		}
	}
	if oldest.IsZero() {
		return
	}
	c.After(15 * time.Second)
	age := Age(a.now(), oldest.UnixNano(), false)
	if age != "now" {
		age += " ago"
	}
	s.Txt(c, "Last updated "+age, s.Type.Meta, s.Text2).Margin(0, appui.PhoneMargin, 8, appui.PhoneMargin)
}

func (a *App) workerBar(c *ui.Context, s *Style, r Route, l AgentList) {
	a.column(c.Key("workers"), func() {
		head := ui.ButtonBase(c.Key("show")).Row().MinHeight(48).PaddingX(appui.PhoneMargin).Gap(8).AlignItems(ui.Center).Label("Show workers").Children(func() {
			ui.Row(c).Grow(1).Basis(0).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
				n := len(l[appui.GroupNeeds])
				need := s.Text2
				if n > 0 {
					need = s.Need
				}
				s.Txt(c, plural(n, "needs you", "need you"), fontSubhead, need)
				s.Txt(c, itoa(len(l[appui.GroupWorking]))+" working", fontSubhead, s.Work)
				s.Txt(c, itoa(len(l[appui.GroupDone]))+" done", fontSubhead, s.Text2)
			})
			Icon(c, "chevron-right", 16, s.Text3).Shrink(0)
		})
		if head.Clicked() {
			// A tablet can show the first conversation without a stack entry.
			a.Open(r, false)
			a.openOver(r, routeWorkers)
		}
		a.workerAge(c, s, r, l)
	})
	s.Hairline(c, 0)
}

func (a *App) workerScreen(c *ui.Context, s *Style, r Route) {
	l := a.workers(r)
	a.header(c, s, "Workers", r.Title+" · "+r.Machine, true, nil)
	a.workerAge(c, s, r, l)
	s.Hairline(c, 0)
	ui.Scroll(c.Key("workers-" + r.key())).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(0, appui.PhoneMargin, 24, appui.PhoneMargin).Children(func() {
			if l.Count() == 0 {
				s.Txt(c, "This agent has no workers.", s.Type.RowLine, s.Text2).Margin(20, 0)
			}
			for g, rows := range l {
				if len(rows) == 0 {
					continue
				}
				s.Section(c.Key(groupNames[g]), groupNames[g], len(rows))
				for i, worker := range rows {
					a.agentRow(c, s, worker, appui.Group(g), false, i == len(rows)-1, true)
				}
			}
		})
	})
}

// reviewingWorker also covers the conversation reached from the list.
func (a *App) reviewingWorker(r Row) bool {
	n := len(a.stack)
	if n == 0 {
		return false
	}
	top := a.stack[n-1]
	return top.Kind == routeWorkers || n > 1 && top.Kind == routeTalk && top.key() == talkRoute(r).key() && a.stack[n-2].Kind == routeTalk
}
