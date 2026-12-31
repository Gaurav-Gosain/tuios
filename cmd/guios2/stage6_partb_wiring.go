//go:build linux || darwin

package main

import (
	"fmt"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func (a *app) wirePartBActions() {
	a.ch.reg.Handle(func() {
		focus := ""
		if s := a.st.Session(a.st.Selected.Peek()); s != nil {
			focus = s.Focus.Peek()
		}
		a.router.ShowLabels(focus)
	}, "gui_pane_picker")
	a.ch.reg.Handle(func() { a.openNavigator("") }, "choose_tree")
	a.ch.reg.Handle(func() { a.openNavigator(a.st.Selected.Peek()) }, "all_windows")
	a.ch.reg.Handle(func() {
		s := a.st.Session(a.st.Selected.Peek())
		if s == nil {
			return
		}
		f := s.Focus.Peek()
		if v := a.browsers[f]; v != nil {
			a.uiCtx.Post(func() {
				if a.browsers[f] == v {
					v.FocusAddress()
				}
			})
			return
		}
		if a.notify != nil {
			a.notify("Focus a browser pane to edit its address.")
		}
	}, "browser.address")

	a.ch.reg.Handle(func() {
		if _, ok := a.ag.SelectNextInGroup(appui.GroupNeeds); ok {
			a.openMode("agents")
			a.ag.OpenViewMode("list")
			return
		}
		if a.notify != nil {
			a.notify("No agent needs you right now.")
		}
	}, "session.attention", "prefix_next_attention", "prefix_jump_notif")

	a.ch.reg.Handle(func() {
		if _, ok := a.ag.StepSelection(1); ok {
			a.openMode("agents")
			a.ag.OpenViewMode("list")
		}
	}, "next_agent")
	a.ch.reg.Handle(func() {
		if _, ok := a.ag.StepSelection(-1); ok {
			a.openMode("agents")
			a.ag.OpenViewMode("list")
		}
	}, "prev_agent")

	a.ch.reg.Handle(func() {
		if _, ok := a.ag.SelectNextInGroup(appui.GroupDone); ok {
			a.openMode("agents")
			a.ag.OpenViewMode("list")
			return
		}
		if a.notify != nil {
			a.notify("No finished agents waiting.")
		}
	}, "prefix_next_finished")

	a.ch.reg.Handle(func() {
		if _, ok := a.ag.SelectLatestMessage(); ok {
			a.openMode("agents")
			a.ag.OpenViewMode("list")
		}
	}, "prefix_last_message")

	a.ch.reg.Handle(func() {
		a.openMode("agents")
		a.ag.OpenViewMode("list")
		a.ag.ToggleMarkSelected()
	}, "inbox_mark")
	a.ch.reg.Handle(func() {
		a.openMode("agents")
		a.ag.OpenViewMode("list")
		a.ag.ToggleMarkAll()
	}, "inbox_mark_all")
	a.ch.reg.Handle(func() {
		a.openMode("agents")
		a.ag.OpenViewMode("list")
		grp := a.ag.StepGrouping()
		if a.notify != nil {
			a.notify("Grouped by " + grp)
		}
	}, "inbox_sort")
	a.ch.reg.Handle(func() {
		next := a.ag.CycleSort()
		a.openMode("agents")
		if a.notify != nil {
			a.notify("Agents filter: " + next)
		}
	}, "inbox_filter")

	a.ch.reg.Handle(func() { a.openMode("files") }, "prefix_explore", "prefix_file_search")

	a.ch.reg.Handle(func() {
		if a.mode.Peek() != "review" {
			a.openMode("review")
		}
		a.Review().StepHunk(1)
	}, "review_next_hunk")
	a.ch.reg.Handle(func() {
		if a.mode.Peek() != "review" {
			a.openMode("review")
		}
		a.Review().StepHunk(-1)
	}, "review_prev_hunk")
	a.ch.reg.Handle(func() {
		if a.mode.Peek() != "review" {
			a.openMode("review")
		}
		a.Review().UndoLastStage()
	}, "review_undo_stage")

	a.ch.reg.Handle(func() { a.stepHost(1) }, "next_host")
	a.ch.reg.Handle(func() { a.stepHost(-1) }, "prev_host")

	a.ch.reg.Handle(func() { a.openForwards() }, "machine.forwards")
	a.ch.reg.Handle(func() {
		if a.tm == nil {
			a.ch.openSettings("hosts")
			return
		}
		items := a.tm.Rows.Peek()
		if a.notify != nil {
			if len(items) == 0 {
				a.notify("No active file transfers.")
			} else {
				a.notify(fmt.Sprintf("%d file transfer(s) in progress.", len(items)))
			}
		}
	}, "prefix_transfers")
}

func (a *app) stepHost(delta int) {
	hosts := []string{""}
	if a.hm != nil {
		for _, r := range a.hm.Reports.Peek() {
			if r.Host != "" && !slices.Contains(hosts, r.Host) {
				hosts = append(hosts, r.Host)
			}
		}
	}
	cur := ""
	if s := a.st.Session(a.st.Selected.Peek()); s != nil {
		cur = s.Host
	} else if a.filesScreen != nil {
		cur = a.filesScreen.Active.Peek()
	}
	at := max(slices.Index(hosts, cur), 0)
	for i := 1; i < len(hosts); i++ {
		idx := (at + delta*i) % len(hosts)
		if idx < 0 {
			idx += len(hosts)
		}
		targetHost := hosts[idx]
		for _, sid := range a.st.Sessions.Peek() {
			if ss := a.st.Session(sid); ss != nil && ss.Host == targetHost {
				a.st.Select(sid)
				if a.filesScreen != nil {
					a.filesScreen.SelectMachine(targetHost)
				}
				return
			}
		}
	}
	if a.notify != nil {
		a.notify("No other machine is connected.")
	}
}
