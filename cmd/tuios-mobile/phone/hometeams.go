package phone

import (
	"maps"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// folds says which agents show under their lead on Home. All keys are of panes.
type folds struct {
	// under holds the agents that have no row of their own.
	under map[string]bool
	// teams are the leads that have a line for their agents.
	teams map[string]teamCount
}

type teamCount struct{ all, asks, stopped, work, quiet int }

// words say first what the person has to look at.
func (n teamCount) words() string {
	var out []string
	if n.asks > 0 {
		out = append(out, plural(n.asks, "asks you", "ask you"))
	}
	if n.stopped > 0 {
		out = append(out, itoa(n.stopped)+" stopped")
	}
	out = append(out, plural(n.all, "agent", "agents"))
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

// foldTeams puts the agents of a lead under its row, so that a lead with twenty
// agents is one thing on Home. An agent that waits or that stopped keeps its own
// row, and so does one that still works when its lead does not.
func foldTeams(b Inbox, teams []appui.Team) folds {
	f := folds{under: map[string]bool{}, teams: map[string]teamCount{}}
	rank, stopped := map[string]int{}, map[string]bool{}
	for i, list := range [][]Row{b.Failed, b.Working, b.Done, b.Ready} {
		for _, r := range list {
			rank[rowPane(r)] = max(1, i)
			stopped[rowPane(r)] = i == 0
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
		var n teamCount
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

// alone are the rows that show by themselves.
func (f folds) alone(rows []Row) []Row {
	return slices.DeleteFunc(slices.Clone(rows), func(r Row) bool { return f.under[rowPane(r)] })
}

// teamLine is the line under the row of a lead. A touch shows its agents below
// it.
func (a *App) teamLine(e entry) {
	key := e.to.key()
	n := func() teamCount { return a.folds.Get().teams[key] }
	ui.Show(func() bool { return n().all > 0 }, func() {
		open := func() bool { a.on(); return a.teamsOpen[key] }
		tap(func() string { return n().words() }, func() {
			a.change(func() { a.teamsOpen[key] = !a.teamsOpen[key] })
		}).Expanded(open).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinHeight(touch), s.Margin(0, 12, 6, 56), s.Padding(8, 10, 8, 14), s.Radius(14), s.Background(tone.Fill)).Children(func() {
			line(func() string { return n().words() }, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start), s.TextColor(func() s.Color {
				if n().asks+n().stopped > 0 {
					return tone.Need
				}
				return tone.Text2
			}))
			ui.Show(open, func() { Icon("chevron-up", 16, tone.Text3) }, func() { Icon("chevron-down", 16, tone.Text3) })
		})
		ui.Show(open, func() {
			rows := ui.NewMemoFunc(func() []entry { a.on(); return a.entries(a.helpers(e.to)) }, equalEntries)
			column(s.Gap(2), s.PaddingLeft(20)).Children(func() {
				a.homeRows(rows, nil)
			})
		})
	})
}
