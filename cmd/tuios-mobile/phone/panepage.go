package phone

import (
	"strings"
	"unicode"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func (a *App) panePage(r Route) {
	p := a.pane(r)
	column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		a.paneHeader(r, p)
		yes := func() bool { return true }
		a.paneView(r, yes, yes).Style(s.Margin(0, 8, 8, 8))
	})
	a.chords(func() Route { return r })
}

func (a *App) choosePane(Route) {}

func (a *App) paneHeader(r Route, p *openPane) {
	row(s.Padding(6, 8, 6, 4), s.Gap(6), s.NoShrink(true)).Children(func() {
		tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("chevron-left", 22, tone.Text)
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Role(ui.RoleHeading).Children(func() {
			named(func() string { return a.paneName(r) }, font.Header, tone.Text)
			line(func() string { return a.paneLine(r, p) }, font.Line, func() s.Color { return tone.Text2 }())
		})
	})
}

func (a *App) paneName(r Route) string {
	a.on()
	if ag, _ := a.agentOf(r.Machine, r.Session, r.Window); ag != nil && ag.Name != "" {
		return ag.Name
	}
	return r.Title
}

func (a *App) paneLine(r Route, p *openPane) string {
	a.on()
	h := p.state.Get()
	if h.err == Offline {
		if h.waiting > 0 {
			return Offline + " Keys wait."
		}
		return Offline + " Retrying."
	}
	words := []string{r.Session, r.Machine}
	harness := r.Harness
	if ag, _ := a.agentOf(r.Machine, r.Session, r.Window); ag != nil && ag.Harness != "" {
		harness = ag.Harness
	}
	if n := harnessName(harness); n != "" {
		words = append(words, n)
	}
	return strings.Join(words, " · ")
}

func named(name func() string, f appui.Font, c s.Color) ui.Element {
	return ui.Spans(func() []ui.Span { return nameSpans(name()) }).
		Style(s.Font(UIFont), s.FontSize(f.Size), s.LineHeight(f.Line/f.Size), s.FontWeight(f.Weight), s.FontFeatures("cv11, ss01"), s.TextColor(c), s.SingleLine(true))
}

func nameSpans(name string) []ui.Span {
	var spans []ui.Span
	add := func(text string, own bool) {
		if text == "" {
			return
		}
		face := s.Font(UIFont)
		if own {
			face = s.Font(symbolsFont)
		}
		spans = append(spans, ui.Span{Text: text, Style: face})
	}
	start, own := 0, false
	for i, r := range name {
		if is := unicode.Is(unicode.Co, r); is != own {
			add(name[start:i], own)
			start, own = i, is
		}
	}
	add(name[start:], own)
	return spans
}
