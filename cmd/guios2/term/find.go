package term

import (
	"context"
	"embed"
	"strconv"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

//go:embed icons/*.svg
var iconFiles embed.FS

func glyph(name string) *ui.SVG {
	b, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic("guios2: no icon " + name)
	}
	return ui.MustParseSVG(b)
}

var (
	searchIcon = glyph("f7-search")
	upIcon     = glyph("f7-chevron-up")
	downIcon   = glyph("f7-chevron-down")
	closeIcon  = glyph("f7-xmark")
)

var (
	findBar = s.Of(s.Position(s.Absolute), s.Top(8), s.Right(12), s.Height(36), s.Padding(0, 4, 0, 12), s.Gap(4),
		s.Direction(s.Horizontal), s.Align(s.Center), s.Radius(10), s.Background(theme.Raised),
		s.BorderWidth(1), s.BorderColor(theme.Line2), s.MaxWidth(s.Percent(90)))
	findIcon  = s.Of(s.Width(14), s.Height(14), s.TextColor(theme.Text3), s.NoShrink(true))
	findField = s.Of(s.Width(180), s.Shrink(1), s.MinWidth(56), s.FontSize(13))
	findCount = s.Of(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(theme.Text4), s.SingleLine(true),
		s.MinWidth(56), s.Margin(0, 4, 0, 0), s.Shrink(1), s.Ellipsis("…"))
	findButton = s.Of(s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(theme.Text3), s.NoShrink(true), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))
	buttonIcon = s.Of(s.Width(16), s.Height(16))
)

// Find opens the find bar on the pane, or selects its text when it is
// open.
func (p *Pane) Find() {
	if p.group != nil {
		p.group.due = nil
	}
	p.finding.Set(true)
	p.findAgain.Set(p.findAgain.Peek() + 1)
}

// FindStep selects the next match, or the one before with back. It opens
// the find bar when it is closed.
func (p *Pane) FindStep(back bool) {
	t := p.term.Peek()
	if !p.finding.Peek() || t == nil {
		p.Find()
		return
	}
	if back {
		t.SearchPrevious()
	} else {
		t.SearchNext()
	}
}

// CloseFind closes the find bar and gives the terminal the keys again.
func (p *Pane) CloseFind() {
	p.stopFindHistory()
	if t := p.term.Peek(); t != nil {
		t.EndSearch()
	}
	p.finding.Set(false)
	p.Focus()
}

type historyFinder interface {
	FetchSearchHistory(context.Context, client.HistoryHolder, int) (bool, error)
}

func (p *Pane) stopFindHistory() {
	if p.stopHistory != nil {
		p.stopHistory()
		p.stopHistory = nil
	}
	p.findProgress.Set("")
}

func (p *Pane) search(t *terminal.Terminal, q string) {
	t.Search(q)
	if q == "" {
		p.stopFindHistory()
		return
	}
	l, ok := p.link.(historyFinder)
	if !ok || p.stopHistory != nil || p.closed {
		return
	}
	v := t.Viewport()
	if v.Alt || v.Cols == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.stopHistory = cancel
	p.findProgress.Set("Searching…")
	c := p.ctx
	go func() {
		limited, err := l.FetchSearchHistory(ctx, t, v.Cols)
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			switch {
			case err != nil:
				p.findProgress.Set("History unavailable. Reopen Find.")
			case limited:
				p.findProgress.Set("History limit reached.")
			default:
				p.findProgress.Set("")
			}
		})
	}()
}

func (p *Pane) findCount() string {
	st, q := p.found.Get(), p.findQuery.Get()
	progress := p.findProgress.Get()
	if q == "" {
		return ""
	}
	if st.Searching || st.Text != q {
		return "Searching…"
	}
	count := ""
	switch {
	case st.Total == 0 && progress == "":
		count = locales.FindNoMatches()
	case st.Total == 0:
		return progress
	case st.Selected == 0:
		count = strconv.Itoa(st.Total) + " " + plural.Word(st.Total, "match", "matches")
	default:
		count = locales.FindCount(strconv.Itoa(st.Selected), strconv.Itoa(st.Total))
	}
	if progress != "" {
		return count + "  " + progress
	}
	return count
}

func iconButton(icon *ui.SVG, label string, fn func()) {
	ui.ButtonBase().Style(findButton).Label(label).Tooltip(label).OnClick(fn).Children(func() {
		ui.Icon(icon).Style(buttonIcon)
	})
}

func (p *Pane) findBar(t *terminal.Terminal) {
	ui.Watch(p.findQuery.Get, func(q, _ string) { p.search(t, q) })
	ui.Row().Style(findBar).Label(locales.FindLabel()).Children(func() {
		ui.Icon(searchIcon).Style(findIcon)
		in := ui.TextInput(p.findQuery).Placeholder(locales.FindPlaceholder()).OnSubmit(t.SearchNext)
		in.Style(findField)
		in.OnKey(func(k ui.KeyEvent) bool {
			switch {
			case k.Key == ui.KeyEscape:
				p.CloseFind()
			case k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0:
				t.SearchPrevious()
			default:
				return false
			}
			return true
		})
		ui.Watch(p.findAgain.Get, func(int, int) {
			in.Focus()
			in.SetTextSelection(0, utf8.RuneCountInString(p.findQuery.Peek()))
		})
		ui.Text(p.findCount).Style(findCount)
		iconButton(upIcon, locales.ActionFindNext(), t.SearchNext)
		iconButton(downIcon, locales.ActionFindPrevious(), t.SearchPrevious)
		iconButton(closeIcon, locales.FindClose(), p.CloseFind)
	})
}
