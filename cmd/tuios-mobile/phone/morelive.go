package phone

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// whileMore reads the cards and the limits of the agents while More is in use.
func (a *App) whileMore() {
	on := func() bool { return a.tab.Get() == TabMore }
	reads := false
	count := func(is bool) {
		if is != reads {
			reads = is
			if is {
				a.tasks.shown++
			} else {
				a.tasks.shown--
			}
		}
	}
	ui.OnCleanup(func() { count(false) })
	ui.Watch(on, func(is, _ bool) {
		count(is)
		if is {
			a.change(a.readTasks)
		}
	})
	if ui.Untrack(on) {
		count(true)
		ui.Current().Post(func() { a.change(a.readTasks) })
	}
	a.offersWhile(on)
}

// boardWords is the line of the board on More: how the work stands.
func (a *App) boardWords() string {
	a.on()
	if !a.tasksRead() {
		return "Cards to do and at work"
	}
	b, parts := a.board(), []string(nil)
	for _, p := range []struct {
		col  appui.Column
		word string
	}{{appui.ColToDo, "to do"}, {appui.ColWorking, "at work"}, {appui.ColReview, "to review"}} {
		if n := len(b[p.col]); n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+p.word)
		}
	}
	if n := len(b[appui.ColNeedsYou]); n > 0 {
		parts = append([]string{countOf(n, "needs you", "need you")}, parts...)
	}
	return cmp.Or(strings.Join(parts, ", "), "No cards to do")
}

// limitRow is what is left of the limits of an agent program.
type limitRow struct {
	harness, name, words string
	left                 float32
}

// limitRows are the limits that are known. A program with the same limits on
// all machines has one row, and else one for each machine.
func (a *App) limitRows() []limitRow {
	a.on()
	var out []limitRow
	seen := map[string]int{}
	var on []string
	for _, m := range a.snap.Machines {
		o := a.form.offers[m.Name]
		if o == nil {
			continue
		}
		for _, g := range o.Agents {
			if g.Quota == nil || g.SignedIn == "no" || g.Quota.Words(a.now()) == "" {
				continue
			}
			r := limitRow{harness: g.Harness, name: g.Label(), words: g.Quota.Words(a.now()), left: g.Quota.Share()}
			if slices.Contains(out, r) {
				continue
			}
			seen[g.Harness]++
			out, on = append(out, r), append(on, m.Name)
		}
	}
	for i := range out {
		if seen[out[i].harness] > 1 {
			out[i].name += " on " + on[i]
		}
	}
	return out
}

func (a *App) limitsPart() {
	rows := ui.NewMemoFunc(a.limitRows, slices.Equal)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		section("Limits", "")
		card(func() {
			ui.For(rows, func(r limitRow) string { return r.harness + r.name }, func(r limitRow) {
				row(s.Gap(14), s.Padding(12, 16)).Children(func() {
					tile(r.harness, 36, lampOff, tone.Raised)
					column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
						line(r.name, font.Name, tone.Text)
						txt(r.words, font.Line, tone.Text2)
						quotaBar(r.left)
					})
				})
			})
		})
	})
}

// quotaBar shows the part of a limit that is left, from 0 to 1.
func quotaBar(left float32) {
	ui.Box().Style(s.Height(4), s.Radius(2), s.MarginTop(6), s.Background(tone.Fill2)).Children(func() {
		color := tone.Text2
		if left < 0.1 {
			color = tone.Need
		}
		ui.Box().Style(s.Height(4), s.Radius(2), s.Width(s.Percent(max(1, left*100))), s.Background(color))
	})
}
