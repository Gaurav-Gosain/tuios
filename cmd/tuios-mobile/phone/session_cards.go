package phone

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const previewEvery = 5 * time.Second

func (a *App) openFromHome(r Route) {
	if !ui.Untrack(a.machineIn(r.Machine)).Up() {
		a.B.Retry(r.Machine)
	}
	a.Open(r, false)
}

type sessionCell struct {
	machine, name, folder string
}

func (a *App) sessionGrid(recent *ui.Memo[[]Machine]) {
	slots := make(map[string]chan struct{})
	cells := ui.NewMemoFunc(func() []sessionCell {
		var out []sessionCell
		for _, m := range recent.Get() {
			for _, ss := range m.State.Sessions {
				out = append(out, sessionCell{m.Name, ss.Name, ss.Folder()})
			}
		}
		return out
	}, slices.Equal)
	const gap = 18
	width := func() s.Length {
		half := (a.width() - railWidth - 2*margin - gap) / 2
		return s.Px(min(450, max(310, half)))
	}
	row(s.Wrap(true), s.Align(s.Stretch), s.Gap(gap), s.PaddingTop(12)).Children(func() {
		ui.For(cells, func(c sessionCell) string { return c.machine + "\x00" + c.name + "\x00" + c.folder }, func(c sessionCell) {
			r := Route{Kind: routeSession, Machine: c.machine, Session: c.name, Title: c.name}
			column(s.Grow(1), s.Basis(width), s.MinWidth(0)).Children(func() {
				if slots[c.machine] == nil {
					slots[c.machine] = make(chan struct{}, 1)
				}
				a.sessionCard(r, c.folder, 13, slots[c.machine])
			})
		})
	})
	empty := ui.NewMemoFunc(func() []string {
		var out []string
		for _, m := range recent.Get() {
			if len(m.State.Sessions) == 0 {
				out = append(out, m.Name)
			}
		}
		return out
	}, slices.Equal)
	column(s.MaxWidth(readWidth), s.Width(s.Fill), s.AlignSelf(s.Center)).Children(func() {
		ui.For(empty, func(n string) string { return n }, func(n string) { a.terminalMachine(n, recent) })
	})
}

func (a *App) sessionCard(r Route, folder string, lines int, slot chan struct{}) {
	of := a.machineIn(r.Machine)
	if folder != "" {
		folder = a.fs.short(r.Machine, folder)
	}
	card := tap(inWords(r.Session, r.Machine, folder), func() { a.openFromHome(r) }).Style(cardStyle)
	in := card.InView(ui.InViewOptions{Amount: 0.05})
	card.Children(func() {
		row(s.Padding(10, 16), s.MinHeight(54), s.Gap(10)).Children(func() {
			Icon("terminal", 20, tone.Accent)
			line(r.Session, font.Header, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.Background(func() s.Color { return machineLamp(of()).color() }))
			line(r.Machine, font.Line, tone.Text2).Style(s.MaxWidth(s.Percent(40)))
			Icon("chevron-right", 18, tone.Text3)
		})
		column(s.Padding(12, 16), s.Background(tone.Pane), s.MinHeight(float32(lines*22+24))).Children(func() {
			ui.Show(func() bool {
				return a.tab.Get() == TabHome && a.routers[TabHome].Path() == "/" && !a.away.Get() && in.Get() && of().Up()
			}, func() { a.previewLines(r, lines, slot) }, func() {
				ui.Show(func() bool { return !of().Up() }, func() { txt("Tap to reconnect.", font.Line, tone.Text2) })
			})
		})
		if folder != "" {
			row(s.MinHeight(46), s.PaddingX(16), s.Gap(8)).Children(func() {
				Icon("folder", 16, tone.Text3)
				pathLine(fixed(folder), font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
		}
	})
}

func (a *App) previewLines(r Route, lines int, slot chan struct{}) {
	c := ui.Current()
	text := ui.NewSignal("Reading output…")
	var stop func()
	var read func()
	var missing string
	ctx, cancel := context.WithCancel(context.Background())
	read = func() {
		params := map[string]any{"session": r.Session, "lines": lines, "trim": true}
		if st := a.known.all[r.key()]; st != nil && st.pane != "" && st.pane != missing && has(a.panes(st), st.pane) {
			params["window"] = st.pane
		}
		go func() {
			select {
			case slot <- struct{}{}:
				defer func() { <-slot }()
			case <-ctx.Done():
				return
			}
			if ctx.Err() != nil {
				return
			}
			var out struct {
				Content string `json:"content"`
			}
			err := a.B.Call(r.Machine, "capture-pane", params, &out)
			a.soon(func() {
				if ctx.Err() != nil {
					return
				}
				if code := dc.VerbErrCode(err); code == "window_not_found" || code == "pty_not_found" {
					missing, _ = params["window"].(string)
				}
				content := strings.TrimRight(out.Content, "\r\n ")
				switch {
				case err != nil:
					content = "Cannot read the output. Tap to open the terminal."
				case content == "":
					content = "No output yet."
				}
				text.Set(content)
				stop = c.After(previewEvery, read)
			})
		}()
	}
	stop = c.After(0, read)
	ui.OnCleanup(func() { cancel(); stop() })
	ui.DynamicOn(text.Get, func(value string) {
		rows := strings.Split(value, "\n")
		for _, v := range rows[max(0, len(rows)-lines):] {
			color := tone.Text
			if strings.HasPrefix(v, "$ ") || v == "$" {
				color = tone.Accent
			}
			line(strings.TrimRight(v, "\r "), font.Line, color).Style(s.Font(MonoFont), s.MinHeight(22), s.SingleLine(true))
		}
	})
}
