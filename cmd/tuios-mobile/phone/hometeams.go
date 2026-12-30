package phone

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type folds struct {
	under map[string]bool
	teams map[string]teamCount
}

type teamCount struct{ all, asks, stopped, work, quiet, inside int }

func (n teamCount) words() string {
	var out []string
	if n.asks > 0 {
		out = append(out, plural(n.asks, "asks you", "ask you"))
	}
	if n.stopped > 0 {
		out = append(out, itoa(n.stopped)+" stopped")
	}
	if n.inside > 0 {
		out = append(out, plural(n.all, "helper", "helpers"))
	} else {
		out = append(out, plural(n.all, "agent", "agents"))
	}
	switch {
	case n.work > 0:
		out = append(out, itoa(n.work)+" at work")
	case n.quiet > 0:
		out = append(out, itoa(n.quiet)+" quiet")
	case len(out) == 1:
		out = append(out, "finished")
	}
	return strings.Join(out, ", ")
}

func rowPane(r Row) string { return paneKey(r.Machine, r.Session(), r.Window()) }

func foldTeams(b Inbox, teams []appui.Team) folds {
	f := folds{under: map[string]bool{}, teams: map[string]teamCount{}}
	rank, stopped := map[string]int{}, map[string]bool{}
	for i, list := range [][]Row{b.Failed, b.Working, b.Done, b.Ready} {
		for _, r := range list {
			key := rowPane(r)
			rank[key] = max(1, i)
			stopped[key] = i == 0
			if r.Agent != nil && len(r.Agent.SubagentList) > 0 {
				n := teamCount{inside: len(r.Agent.SubagentList), all: len(r.Agent.SubagentList)}
				for _, h := range r.Agent.SubagentList {
					if h.State == "running" {
						n.work++
					}
				}
				f.teams[key] = n
			}
		}
	}
	for _, t := range teams {
		pane := func(m appui.TeamMember) string {
			return paneKey(m.Machine, m.Agent.Session, m.Agent.Window)
		}
		lead := rank[pane(t.Lead)]
		if lead == 0 {
			continue
		}
		n := f.teams[pane(t.Lead)]
		for _, m := range t.Members {
			n.all++
			switch m.Agent.State {
			case dc.AgentNeedsInput:
				n.asks++
				continue
			case dc.AgentErrored:
				n.stopped++
				continue
			case dc.AgentWorking:
				n.work++
			case dc.AgentUnknown:
				n.quiet++
			}
			if own := rank[pane(m)]; own >= lead && !stopped[pane(m)] {
				f.under[pane(m)] = true
			}
		}
		f.teams[pane(t.Lead)] = n
	}
	return f
}

func (f folds) equal(o folds) bool {
	return maps.Equal(f.under, o.under) && maps.Equal(f.teams, o.teams)
}

func (f folds) alone(rows []Row) []Row {
	return slices.DeleteFunc(slices.Clone(rows), func(r Row) bool { return f.under[rowPane(r)] })
}

func (a *App) teamLine(e entry) {
	key := e.to.key()
	n := func() teamCount { return a.folds.Get().teams[key] }
	ui.Show(func() bool { return n().all > 0 }, func() {
		open := func() bool { a.on(); return a.teamsOpen[key] }
		tap(func() string { return n().words() }, func() {
			a.change(func() { a.teamsOpen[key] = !a.teamsOpen[key] })
		}).Expanded(open).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinHeight(touch), s.Margin(0, 12, 4, 64), s.Padding(8, 12), s.Radius(12), s.Background(tone.Fill)).Children(func() {
			txt(func() string { return n().words() }, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start), s.TextColor(func() s.Color {
				if n().asks+n().stopped > 0 {
					return tone.Need
				}
				return tone.Text2
			}))
			ui.Show(open, func() { Icon("chevron-up", 16, tone.Text3) }, func() { Icon("chevron-down", 16, tone.Text3) })
		})
		ui.Show(open, func() {
			rows := ui.NewMemoFunc(func() []entry { a.on(); return a.entries(a.helpers(e.to)) }, equalEntries)
			column(s.Gap(2), s.PaddingLeft(24)).Children(func() {
				ui.Show(func() bool { return n().inside > 0 }, func() { a.insideHelpers(e.to) })
				a.homeRows(rows, nil)
			})
		})
	})
}

func (a *App) insideHelpers(r Route) {
	list := ui.NewMemoFunc(func() []dc.SubagentInfo {
		a.on()
		if ag := a.rowAt(r).Agent; ag != nil {
			return slices.Clone(ag.SubagentList)
		}
		return nil
	}, slices.Equal)
	column(s.Padding(4, 12, 8, 12)).Children(func() {
		section("Without a pane", func() string { return itoa(len(list.Get())) }).Style(s.PaddingTop(8))
		ui.For(list, func(h dc.SubagentInfo) string { return h.ID }, func(h dc.SubagentInfo) {
			name := oneLine(cmp.Or(h.Description, h.Type, "Helper"), 80)
			state, words := "At work", cmp.Or(h.Now, h.Last)
			if h.State != "running" {
				state, words = "Finished", cmp.Or(h.Result, h.Last)
			}
			column(s.Gap(2), s.PaddingY(8)).Children(func() {
				line(name, font.Name, tone.Text).TruncateMiddle()
				txt(inWords(state, oneLine(words, 160)), font.Line, tone.Text2).Style(s.MaxLines(2))
			})
		})
	})
}
