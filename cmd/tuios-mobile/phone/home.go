package phone

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type entry struct {
	key, name, where, words, why string
	short                        string
	asks                         string
	code                         bool
	waits                        bool
	harness                      string
	lamp                         lamp
	since                        int64
	quiet                        int64
	timer                        bool
	past                         bool
	seen                         string
	to                           Route
}

func entryOf(r Row) entry {
	e := entry{key: r.Key(), name: r.Name(), where: meta(r.Session(), r.Machine), words: cmp.Or(r.Line(), r.Task()), harness: r.Harness(), lamp: lampOf(r), since: r.Since,
		timer: r.State == dc.AgentWorking && r.Item == nil, to: routeOf(r)}
	if r.Item != nil {
		e.seen = seenKey(r.Machine, r.Item.ID)
		e.asks, e.words, e.code = askWords(r, e.words)
		e.waits = waitsForAnswer(r.Item)
	}
	return e
}

func (a *App) about(e entry) {
	switch {
	case e.asks != "":
		line(e.asks, font.Line, tone.Text)
		switch {
		case e.code && e.words != "":
			mono(e.words, font.Command, tone.Text2).Style(s.SingleLine(true))
		case e.words != "":
			line(e.words, font.Line, tone.Text2)
		}
	case e.words != "":
		txt(e.words, font.Line, tone.Text2).Style(s.MaxLines(2))
	}
	if e.why != "" {
		txt(e.why, font.Small, tone.Text3)
	}
	if e.quiet != 0 {
		words := func() string { a.clock.Get(); return silence(a.now(), e.quiet) }
		ui.Show(func() bool { return words() != "" }, func() {
			txt(func() string { return words() + "." }, font.Small, tone.Text3)
		})
	}
}

func itemRoute(r Row) Route {
	to := pageOf(routeItem, r)
	if r.Item != nil {
		to.Label = r.Item.ID
	}
	return to
}

func routeOf(r Row) Route {
	if r.Session() == "" && r.Window() == "" {
		return itemRoute(r)
	}
	switch appui.TouchOf(r.Agent, r.Item) {
	case appui.TouchTalk:
		return pageOf(routeTalk, r)
	case appui.TouchPane:
		return pageOf(routePane, r)
	}
	return itemRoute(r)
}

func (a *App) entries(rows []Row) []entry {
	out := make([]entry, len(rows))
	for i, r := range rows {
		out[i] = entryOf(r)
		if r.Agent == nil || r.Agent.QuietSince == 0 || r.Item != nil {
			out[i].why = a.noteAt(r)
		} else if w := a.helping(r); w != "" {
			out[i].why = w + "."
		} else {
			out[i].quiet = r.Agent.QuietSince
		}
		out[i].short = a.shortPlace(r)
	}
	return out
}

func (a *App) shortPlace(r Row) string {
	name := r.Session()
	if name == "" || a.sessionsNamed(name) != 1 {
		return meta(name, r.Machine)
	}
	return name
}

func (a *App) sessionsNamed(name string) int {
	n := 0
	for _, m := range a.snap.Machines {
		if slices.ContainsFunc(m.State.Sessions, func(x dc.SessionRow) bool { return x.Name == name }) {
			n++
		}
	}
	return n
}

func questions(b Inbox) []Row {
	if b.Decision == nil {
		return b.Waiting
	}
	return append([]Row{*b.Decision}, b.Waiting...)
}

func (a *App) home() { ui.Show(a.alone, a.homeAlone, a.homeList) }

func equalEntries(x, y []entry) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

func homeLine(b Inbox) string {
	var parts []string
	for _, p := range []struct {
		n    int
		word string
	}{{len(b.Working), "at work"}, {len(b.Failed), "stopped"}, {len(b.Done), "finished"}} {
		if p.n > 0 {
			parts = append(parts, strconv.Itoa(p.n)+" "+p.word)
		}
	}
	if len(parts) == 0 && len(b.Ready) > 0 {
		return strconv.Itoa(len(b.Ready)) + " ready"
	}
	return cmp.Or(strings.Join(parts, ", "), "Show agents")
}

const homeTile = 40

func (a *App) homeRows(rows *ui.Memo[[]entry], under func(entry)) {
	a.workRows(rows, a.homeRow, func(r Route) { a.Open(r, a.isWide()) }, under)
}

func (a *App) workRows(rows *ui.Memo[[]entry], face func(entry), open func(Route), under func(entry)) {
	list(rows, func(e entry) string { return e.key }, func(k string, now func() entry, content func(func(entry))) {
		to := func(kind routeKind) func() {
			return func() {
				r := now().to
				r.Kind, r.Label = kind, ""
				if kind == routeFiles {
					r.Window, r.Title = "", r.Session
				}
				open(r)
			}
		}
		talk := act{icon: "message-square", name: "Message", run: to(routeTalk)}
		pane := act{icon: "terminal", name: "Terminal", run: to(routePane)}
		row := a.swipes(k, talk, pane, func() { content(face) })
		a.onHold(row, now().name, func() { face(now()) }, func() []act {
			e := now()
			var out []act
			if e.to.Kind == routeItem {
				out = append(out, act{icon: "circle-alert", name: "Open the question", run: func() { open(now().to) }})
			}
			out = append(out,
				act{icon: "message-square", name: "Open the conversation", run: talk.run},
				act{icon: "terminal", name: "Open the terminal", run: pane.run},
				act{icon: "folder", name: "Files", run: to(routeFiles)},
				act{icon: "copy", name: "Copy the name", run: func() { a.copy(now().name) }})
			if e.harness != "" && e.to.Window != "" {
				out = append(out, a.muteAct(e.to, e.name))
			}
			if e.timer {
				r := e.to
				r.Kind = routeTalk
				out = append(out, act{icon: "square", name: "Stop the work", danger: true, run: func() { a.stopWork(r) }})
			}
			return out
		})
		if under != nil {
			content(under)
		}
	})
}

func (a *App) homeRow(e entry) {
	open := func() bool {
		r, ok := a.top()
		return a.hasList() && (ok && a.path(r) == a.path(e.to) || !ok && a.first.Get() == e.key)
	}
	across := func() s.Alignment {
		if e.asks+e.words+e.why == "" && a.scale() < largeText {
			return s.Center
		}
		return s.Start
	}
	face := tap(strings.Join(strings.Fields(e.name+", "+e.where+", "+e.asks+" "+e.words), " "), func() { a.opensHead(e.to) }).
		Style(s.Direction(s.Horizontal), s.Align(across), s.Gap(12), s.PaddingX(12), s.PaddingY(func() float32 {
			if a.hasList() {
				return 12
			}
			return 8
		}), s.MinHeight(64), s.Radius(12), s.Dynamic(func() s.Attr {
			if open() {
				return s.Of(s.Background(tone.Raised))
			}
			return s.Of(s.Background(s.Transparent))
		})).AccessSelected(open).Children(func() {
		ui.Box().Style(s.PaddingTop(func() float32 {
			if across() == s.Center {
				return 0
			}
			return 2
		})).Children(func() { a.tileOf(e.to, e.harness, homeTile, e.lamp, tone.Ground).Style(a.goes(e.to, headIcon)) })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			row(s.Gap(8)).Children(func() {
				line(e.name, font.Name, tone.Text).Style(s.Shrink(1), a.goes(e.to, headName)).TruncateMiddle()
				ui.Show(func() bool { return a.scale() < largeText }, func() {
					line(e.short, font.Line, tone.Text3).Style(s.Grow(1), s.Basis(0), s.MinWidth(func() s.Length { return s.Px(a.scale() * min(60, 12*float32(len(e.short)))) }))
				}, func() { ui.Box().Style(s.Grow(1)) })
				txt(func() string {
					a.clock.Get()
					return Age(a.now(), e.since, e.timer)
				}, font.Small, tone.Text3).Style(tabular, s.NoWrap(true))
			})
			ui.Show(func() bool { return a.scale() >= largeText }, func() { line(e.short, font.Line, tone.Text3) })
			a.about(e)
		})
	})
	if e.seen != "" {
		a.lights(face, e.seen)
	}
}
