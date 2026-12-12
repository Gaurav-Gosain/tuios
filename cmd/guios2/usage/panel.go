package usage

import (
	"cmp"
	"embed"
	"path/filepath"
	"slices"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/chart"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

//go:embed icons/*.svg
var iconFiles embed.FS

var iconClose = func() *ui.SVG {
	b, err := iconFiles.ReadFile("icons/lucide-x.svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}()

// Deps are what the panel needs.
type Deps struct {
	Store *store.Store
	// Read asks the daemon for the usage, from the sampler's goroutine.
	Read func(out *Reply) error
	// Post runs fn on the UI thread, from another goroutine.
	Post func(fn func())
}

// Usage is the usage panel and its sampler.
type Usage struct {
	d Deps
	// Shown tells whether the panel shows.
	Shown *ui.Signal[bool]
	view  *ui.Signal[*View]
	s     sampler
}

// New returns the panel, hidden.
func New(d Deps) *Usage {
	return &Usage{d: d, Shown: ui.NewSignal(false), view: ui.NewSignal[*View](nil), s: sampler{wake: make(chan struct{}, 1)}}
}

// Toggle shows the panel or hides it. The sampler runs only while it
// shows.
func (u *Usage) Toggle() {
	u.Shown.Set(!u.Shown.Peek())
	u.sync(u.Shown.Peek())
}

var (
	panel = s.Of(s.Position(s.Absolute), s.Right(16), s.Top(theme.TopBar+4), s.Width(300), s.ZIndex(800), s.Radius(12),
		s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2), s.Padding(10, 12, 12, 12), s.Gap(8),
		s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Spread: -10, Color: s.RGBA(0, 0, 0, 0.6)}), s.TextColor(theme.Text))
	head     = s.Of(s.Direction(s.Horizontal), s.Align(s.Center))
	headText = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Text2), s.Grow(1))
	small    = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.LineHeight(1.4))
	section  = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.MarginTop(4))
	rowStyle = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	label    = s.Of(s.FontSize(13), s.Width(58), s.SingleLine(true))
	figure   = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.SingleLine(true))
	name     = s.Of(s.FontSize(13), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
	closeBtn = s.Of(s.Width(20), s.Height(20), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.TextColor(theme.Text3), s.Hover(s.Background(s.Palette.SurfaceHover)))
)

// View shows the panel at the top right while it shows. Call it once in
// the window's view.
func (u *Usage) View() {
	ui.Show(u.Shown, func() {
		ui.Column().Style(panel).Label(locales.UsageTitle()).Children(func() {
			ui.Row().Style(head).Children(func() {
				ui.Text(locales.UsageTitle()).Style(headText)
				ui.ButtonBase().Style(closeBtn).Label(locales.UsageHide()).Tooltip(locales.UsageHide()).OnClick(u.Toggle).
					Children(func() { ui.Icon(iconClose).Style(s.Width(12), s.Height(12)) })
			})
			ui.DynamicOn(u.view.Get, u.body)
		})
	})
}

func (u *Usage) body(v *View) {
	switch {
	case v == nil:
		ui.Text(locales.UsageReading()).Style(small)
		return
	case !v.supported:
		ui.Text(locales.UsageNotSupported()).Style(small)
	}
	ui.Text(locales.UsageMachine()).Style(section)
	if v.loadOK && v.cores > 0 {
		meterRow(locales.UsageLoad(), v.load, theme.Accent, strconv.FormatFloat(v.load1, 'f', 1, 64), locales.UsageOfCores(v.cores))
	}
	meterRow(locales.UsageMemory(), v.mem, theme.Need, strconv.Itoa(int(v.memPct+0.5))+"%", "")
	if !v.supported || u.d.Store == nil {
		return
	}
	ui.Dynamic(func() { u.panes(v) })
}

type paneRow struct {
	id, name string
	pu       *pane
}

func (u *Usage) panes(v *View) {
	st := u.d.Store
	sess := st.Session(st.Selected.Get())
	if sess == nil {
		return
	}
	var rows []paneRow
	for _, id := range sess.Panes.Get() {
		p := st.Pane(id)
		if p == nil {
			continue
		}
		pu := v.panes[paneKey(sess.Name.Peek(), id)]
		if pu == nil {
			continue
		}
		d := p.Data.Peek()
		n := d.Process
		if n == "" {
			n = cmp.Or(d.Shell, "shell")
			if d.Dir != "" {
				n += " · " + filepath.Base(d.Dir)
			}
		}
		rows = append(rows, paneRow{id, n, pu})
	}
	slices.SortStableFunc(rows, func(x, y paneRow) int { return cmp.Compare(y.pu.cpuNow, x.pu.cpuNow) })
	ui.Text(locales.UsagePanes()).Style(section)
	if len(rows) == 0 {
		ui.Text(locales.UsageNoPanes()).Style(small)
	}
	for i, r := range rows {
		if i >= 6 {
			break
		}
		ui.Column().Style(s.Gap(3)).Children(func() {
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(r.name).Style(name)
				ui.Text(bytesText(r.pu.rss)).Style(small, s.SingleLine(true))
			})
			ui.Row().Style(rowStyle).Children(func() {
				spark(r.pu.cpu, 100, theme.Accent, 16)
				ui.Text(cpuText(r.pu.cpuNow)).Style(figure, s.Width(44), s.TextAlign(s.End))
			})
		})
	}
}

func meterRow(text string, sr series, col func() s.Color, fig, note string) {
	ui.Row().Style(rowStyle).Children(func() {
		ui.Text(text).Style(label)
		spark(sr, 100, col, 18)
		ui.Column().Style(s.Align(s.End)).Children(func() {
			ui.Text(fig).Style(figure)
			if note != "" {
				ui.Text(note).Style(small, s.FontSize(11))
			}
		})
	})
}

func moves(sr series) bool {
	if len(sr) < 3 {
		return false
	}
	lo, hi := slices.Min(sr), slices.Max(sr)
	return hi-lo > max(hi*0.02, 1e-3)
}

func spark(sr series, top float32, col func() s.Color, h float32) {
	box := ui.Box().Style(s.Height(h), s.Grow(1), s.MinWidth(40), s.Radius(4))
	if !moves(sr) {
		return
	}
	n := len(sr)
	xs := make([]float32, n)
	ys := make([]float32, n)
	for i, v := range sr {
		xs[i] = float32(i) / float32(max(n-1, 1))
		ys[i] = min(v/top, 1)*0.9 + 0.05
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		c := col()
		fill := c
		fill.A = 36
		p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveMonotone), fill)
		p.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 1.5, c)
	})
}
