package term

import (
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/inbox"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
)

const (
	barHeight = 52
	barInset  = 10
	armWindow = 3 * time.Second
)

var (
	barRow = s.Of(s.Position(s.Absolute), s.Left(barInset), s.Right(barInset), s.Bottom(barInset), s.Height(barHeight),
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(0, 10, 0, 16), s.Radius(10),
		s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2))
	barDot      = s.Of(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(theme.Need), s.NoShrink(true))
	barQuestion = s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
	barTarget   = s.Of(s.FontSize(12.5), s.TextColor(theme.Text3), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
	barNote     = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
	barArmed    = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Need), s.Wrap(true), s.MaxLines(2), s.LineHeight(1.25), s.Shrink(1), s.MinWidth(0))
	barGap      = s.Of(s.Grow(1), s.MinWidth(0))
	barButton   = s.Of(s.Height(30), s.Padding(0, 12), s.Gap(8), s.Radius(8), s.Direction(s.Horizontal), s.Align(s.Center), s.NoShrink(true))
	barDeny     = s.Of(s.Background(theme.Fill2), s.TextColor(theme.Text), s.Hover(s.Background(s.Palette.SurfaceHover)))
	barAllow    = s.Of(s.Background(theme.Accent), s.TextColor(theme.AccentInk), s.Hover(s.Opacity(0.9)))
	barLabel    = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true))
	barKeys     = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.Opacity(0.6), s.SingleLine(true))
)

var (
	allowMods, allowKey = ui.Cmd, ui.KeyEnter
	denyMods, denyKey   = ui.Cmd | ui.Shift, ui.KeyX
)

func (p *Pane) inbox() *inbox.Inbox {
	if p.hooks == nil {
		return nil
	}
	return p.hooks.Inbox
}

func (p *Pane) approval() (daemonclient.AttentionItem, bool) {
	in := p.inbox()
	if in == nil {
		return daemonclient.AttentionItem{}, false
	}
	return in.Approval(p.ID)
}

func (p *Pane) lift() float32 {
	if _, ok := p.approval(); !ok {
		return 0
	}
	if t := p.term.Get(); t == nil || t.HistoryRows() == 0 {
		return 0
	}
	return barHeight + 2*barInset
}

func (p *Pane) decisionBar() {
	in := p.inbox()
	if in == nil {
		return
	}
	ui.Watch(func() string {
		if it, ok := p.approval(); ok {
			return inbox.Key(it)
		}
		return ""
	}, func(k, _ string) {
		p.armed.Set("")
		if it, ok := p.approval(); ok && k != "" {
			in.Peek(it, p.decideWaiting)
		}
	})
	shown := ui.NewMemo(func() bool { _, ok := p.approval(); return ok })
	ui.Show(shown.Get, func() {
		ui.Row().Style(barRow).Label(locales.CockpitAllowTool("")).Children(func() {
			ui.Box().Style(barDot)
			ui.Dynamic(func() {
				it, ok := p.approval()
				if !ok {
					return
				}
				pk := in.Prompt(p.ID)
				q, target, shell := inbox.Ask(it, pk)
				if q == "" {
					q = locales.CockpitAllowTool(it.Name) + "?"
				}
				switch {
				case p.armed.Get() != "":
					warn := locales.CockpitClickAgain()
					ui.Text(warn).Style(barArmed).Tooltip(warn)
				case target != "":
					ui.Text(q).Style(barQuestion)
					var label ui.Element
					if shell {
						label = ui.Spans(commandRuns(target))
					} else {
						label = ui.Text(target)
					}
					label.Style(barTarget, s.Font(Font(p.set).Family)).Tooltip(target)
				default:
					ui.Text(q).Style(barQuestion)
				}
				ui.Box().Style(barGap)
				opts := inbox.Options(it, pk)
				if !inbox.Held(it) && pk != nil && len(opts) == 0 {
					ui.Text(locales.CockpitAnswerInPane()).Style(barNote)
					return
				}
				if slices.Contains(opts, "deny") {
					p.barButton(locales.NoteDeny(), keyLabel(denyMods, denyKey), barDeny, func() { p.decide("deny") })
				}
				if slices.Contains(opts, "once") {
					p.barButton(locales.NoteAllow(), keyLabel(allowMods, allowKey), barAllow, func() { p.decide("once") })
				}
			})
		})
	})
}

func commandRuns(text string) []ui.Span {
	spans := diffview.CommandSpans(text)
	runs := make([]ui.Span, len(spans))
	for i, sp := range spans {
		ink := theme.Text3
		switch sp.Class {
		case diffview.Keyword, diffview.Attr, diffview.Type:
			ink = theme.AccentText
		case diffview.Func, diffview.Builtin:
			ink = theme.Work
		case diffview.String:
			ink = theme.Ok
		case diffview.Number, diffview.Operator:
			ink = theme.Need
		}
		runs[i] = ui.Span{Text: text[sp.Start:sp.End], Style: s.Of(s.TextColor(ink()))}
	}
	return runs
}

func keyLabel(mods ui.Modifiers, key ui.Key) string {
	k, ok := keys.KeyString(mods, key)
	if !ok {
		return ""
	}
	return keys.Label(k)
}

func (p *Pane) barButton(label, hint string, look s.Attr, fn func()) {
	tip := label
	if hint != "" {
		tip = label + " (" + hint + ")"
	}
	ui.ButtonBase().Style(barButton, look).Label(label).Tooltip(tip).OnClick(fn).Children(func() {
		ui.Text(label).Style(barLabel)
		if hint != "" {
			ui.Text(hint).Style(barKeys)
		}
	})
}

func (p *Pane) barKey(mods ui.Modifiers, key ui.Key) bool {
	var decision string
	switch {
	case mods == allowMods && key == allowKey:
		decision = "once"
	case mods == denyMods && key == denyKey:
		decision = "deny"
	default:
		return false
	}
	it, ok := p.approval()
	if !ok {
		return false
	}
	in := p.inbox()
	pk := in.Prompt(p.ID)
	if !slices.Contains(inbox.Options(it, pk), decision) {
		return false
	}
	p.decide(decision)
	return true
}

func (p *Pane) decide(decision string) {
	in := p.inbox()
	it, ok := p.approval()
	if in == nil || !ok {
		return
	}
	pk := in.Prompt(p.ID)
	if !inbox.Held(it) && pk == nil {
		p.waiting = decision
		in.Peek(it, p.decideWaiting)
		return
	}
	p.waiting = ""
	if !slices.Contains(inbox.Options(it, pk), decision) {
		p.notify(locales.CockpitAnswerInPane())
		return
	}
	if decision != "deny" && inbox.Risky(it, pk) && p.armed.Peek() != decision {
		p.armed.Set(decision)
		if p.ctx != nil {
			p.ctx.After(armWindow, func() { p.armed.Set("") })
		}
		return
	}
	p.armed.Set("")
	in.Decide(it, pk, decision)
	p.Focus()
}

func (p *Pane) decideWaiting() {
	if d := p.waiting; d != "" {
		p.decide(d)
	}
}
