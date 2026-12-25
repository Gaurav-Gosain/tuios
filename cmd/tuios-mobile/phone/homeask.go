package phone

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// homeAsk is the view with the text box for new work. The box is the one of
// New, with the same text, so a change of the view keeps it. It stands alone
// where the keyboard leaves no room for a whole question.
func (a *App) homeAsk() {
	v := a.newViewMemo()
	f := a.form
	ui.Watch(f.text.Get, func(_, _ string) { a.keepForm() })
	a.offersWhile(func() bool { return a.homeNow() == viewAsk && a.tab.Get() == TabHome })
	ui.Show(func() bool { return !a.newOpen.Get() }, func() {
		a.sheetAs(f.agents, "Agent", func() string { return "Agent on " + v.Get().Machine }, 0.62, func() { a.agentList(v) })
		a.sheetAs(f.places, "Folder", fixed("Folder"), 0.92, func() {
			ui.Show(func() bool { a.on(); return v.Get().canCopy && f.browse.Machine == "" }, a.copyRow)
			a.folderPage()
		})
	})
	tight, size, safe := tightOver(), ui.Current().Size(), ui.Current().SafeArea()
	alone := func() bool {
		in := safe.Get()
		return in.Bottom >= keyboardRoom && size.Get().Height-in.Top-in.Bottom < 400*a.scale()
	}
	a.homePage(fixed("What do you need done?"), nil, func() {
		column(s.Gap(8), s.PaddingTop(8)).Children(func() {
			ui.Show(func() bool { return !tight() }, func() { column(s.Gap(4)).Children(func() { a.newNotes(v, notesHome) }) })
			a.homeBox(v)
		})
	}, func() {
		ui.Show(func() bool { return !alone() }, func() {
			a.homeQuestions("Needs you")
			a.homeAgents("Your agents", func(b Inbox) []Row { return slices.Concat(b.Failed, b.Working, b.Done, b.Ready, b.Snoozed) })
			a.homeNotices()
		})
	})
}

// offersWhile reads what the machines offer while on holds, and again when a
// machine comes back or its connection was replaced.
func (a *App) offersWhile(on func() bool) {
	up := func() string {
		if a.on(); !on() {
			return ""
		}
		var names []string
		for _, m := range a.snap.Machines {
			if m.Up() {
				names = append(names, m.Name+" "+strconv.Itoa(a.linkNo(m.Name)))
			}
		}
		return strings.Join(names, "\n")
	}
	for _, m := range a.snap.Machines {
		if m.Up() && ui.Untrack(on) {
			a.loadOffer(m.Name)
		}
	}
	ui.Watch(up, func(now, _ string) {
		if now != "" {
			a.readOffers()
		}
	})
}
