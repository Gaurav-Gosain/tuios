package phone

import (
	"context"

	"slices"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	previewEvery     = 5 * time.Second
	previewRows      = 13
	previewRowHeight = 22
	previewPadding   = 12
	sessionHeader    = 54
	sessionFooter    = 46
)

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
	const pageHead, pageFoot = 88, 24
	size, safe := ui.Current().Size(), ui.Current().SafeArea()
	lines := ui.NewMemo(func() int {
		if len(cells.Get()) <= 2 {
			return previewRows
		}
		in := safe.Get()
		room := size.Get().Height - in.Top - in.Bottom - pageHead - pageFoot - gap
		available := int(room/2) - sessionHeader - sessionFooter - 2*previewPadding
		return min(previewRows, max(4, available/previewRowHeight))
	})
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
				a.sessionCard(r, c.folder, previewRows, lines.Get, slots[c.machine])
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

func (a *App) sessionCard(r Route, folder string, lines int, visible func() int, slot chan struct{}) {
	of := a.machineIn(r.Machine)
	if folder != "" {
		folder = a.fs.short(r.Machine, folder)
	}
	card := tap(inWords(r.Session, r.Machine, folder), func() { a.openFromHome(r) }).Style(cardStyle)
	in := card.InView(ui.InViewOptions{Amount: 0.05})
	card.Children(func() {
		row(s.Padding(10, 16), s.MinHeight(sessionHeader), s.Gap(10)).Children(func() {
			Icon("terminal", 20, tone.Accent)
			line(r.Session, font.Header, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.Background(func() s.Color { return machineLamp(of()).color() }))
			line(r.Machine, font.Line, tone.Text2).Style(s.MaxWidth(s.Percent(40)))
			Icon("chevron-right", 18, tone.Text3)
		})
		column(s.Padding(previewPadding, 16), s.Background(tone.Pane), s.MinHeight(func() float32 { return float32(visible()*previewRowHeight + 2*previewPadding) })).Children(func() {
			ui.Show(func() bool {
				return a.tab.Get() == TabHome && a.routers[TabHome].Path() == "/" && !a.away.Get() && in.Get() && of().Up()
			}, func() { a.previewLines(r, lines, visible, slot) }, func() {
				ui.Show(func() bool { return !of().Up() }, func() { txt("Tap to reconnect.", font.Line, tone.Text2) })
			})
		})
		if folder != "" {
			row(s.MinHeight(sessionFooter), s.PaddingX(16), s.Gap(8)).Children(func() {
				Icon("folder", 16, tone.Text3)
				pathLine(fixed(folder), font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
		}
	})
}

func (a *App) previewLines(r Route, lines int, visible func() int, slot chan struct{}) {
	c := ui.Current()
	text := ui.NewSignal("Reading output…")
	var stop func()
	var read func()
	var missing string
	ctx, cancel := context.WithCancel(context.Background())
	read = func() {
		params := map[string]any{"session": r.Session, "lines": lines, "trim": true, "styled": true}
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
	type preview struct {
		value string
		dark  bool
		pane  s.Color
		lines int
	}
	ui.DynamicOn(func() preview {
		theme := c.Theme()
		return preview{text.Get(), theme.Dark, theme.Resolve(tone.Pane), visible()}
	}, func(v preview) {
		pal := panePalette(v.dark, v.pane)
		rows := pal.CaptureLines(v.value)
		for _, row := range rows[max(0, len(rows)-v.lines):] {
			coded(previewSpans(row), font.Line).Style(s.MinHeight(previewRowHeight), s.SingleLine(true), s.MinWidth(0))
		}
	})
}

func previewSpans(row termview.Line) []ui.Span {
	spans := make([]ui.Span, 0, len(row.Runs))
	for _, run := range row.Runs {
		look := s.TextColor(inkOf(run))
		if run.Bg != nil {
			look = s.Of(look, s.Background(col(run.Bg)))
		}
		if run.Bold {
			look = s.Of(look, s.FontWeight(700))
		}
		if run.Italic {
			look = s.Of(look, s.Italic(true))
		}
		spans = append(spans, ui.Span{Text: run.Text, Style: look})
	}
	return spans
}
