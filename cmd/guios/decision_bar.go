package main

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
)

const (
	hDecisionBar = 50
	barInset     = 12
)

func (a *App) barLift(body ui.Element, t *terminal.Terminal, deciding bool) float32 {
	lift := float32(0)
	if deciding && t.HistoryRows() > 0 {
		lift = hDecisionBar + 2*barInset
	}
	if motionStill {
		return lift
	}
	return body.AnimateTo("lift", lift, motionOpen)
}

type ckBarWait struct {
	host, window, key, decision string
}

func (a *App) decisionItem(p *proto.Pane) (daemonclient.AttentionItem, client.Agent, bool) {
	if p.Status != proto.Waiting || !a.ck.loaded {
		return daemonclient.AttentionItem{}, client.Agent{}, false
	}
	host := a.hostOf(p.ID).name
	for _, it := range a.ck.items {
		if it.Window != p.ID || !strings.EqualFold(it.Host, host) || !a.ckAnswerable(it) || ckIsQuestion(it) {
			continue
		}
		if _, done := a.ck.answered[it.ID]; done {
			break
		}
		return it, client.Agent{Session: it.Session, Window: it.Window, Name: it.Name, Host: it.Host}, true
	}
	return daemonclient.AttentionItem{}, client.Agent{}, false
}

func (a *App) decisionBar(c *ui.Context, pal *palette, p *proto.Pane, focused bool) {
	it, ag, ok := a.decisionItem(p)
	if !ok {
		return
	}
	ck := &a.ck
	held := ckHeld(it)
	now := c.Now()
	if !held && focused {
		a.ckFetchPeek(ag, it)
	}
	pk := ck.peek
	if !pk.of(it.Host, p.ID) {
		pk = nil
	}
	opts := a.ckOptions(it, pk)
	if !held && pk != nil && pk.loading {
		opts = a.ckOptions(it, nil)
	}
	unread := !held && pk != nil && !pk.loading && len(opts) == 0
	risky := len(it.Risk) > 0 || pk != nil && len(pk.risk) > 0
	key := ckShownKey(it)
	armed := ck.armed.decision != "" && ck.armed.item == key && now.Sub(ck.armed.at) <= ckRiskWindow
	if armed {
		c.After(ck.armed.at.Add(ckRiskWindow).Sub(now))
	}
	verb, target := barAsk(it, pk)
	if verb == "" {
		verb = locales.CockpitWaits(ag.Name, ago(it.Since/int64(time.Millisecond), now))
	}
	bar := ui.Row(c.Key("decision")).Absolute().Left(barInset).Right(barInset).Bottom(barInset).Height(hDecisionBar).Padding(0, 9, 0, 16).Gap(10).
		Radius(rPane).AlignItems(ui.Center).Background(pal.popover).Transition(openMotion())
	raised(bar, pal)
	bar.Children(func() {
		needDot(c, pal, 7)
		oneLine(c, verb, fsBody, wMedium).TextColor(pal.text).Shrink(0)
		switch {
		case armed:
			oneLine(c, locales.CockpitClickAgain(), fsSmall, wMedium).TextColor(pal.text).Grow(1).Shrink(1)
		case target != "":
			oneLine(c, target, fsCode, 0).Font(a.termFamily()).TextColor(pal.textMuted).Grow(1).Shrink(1).Tooltip(target)
		default:
			ui.Spacer(c)
		}
		switch {
		case unread:
			oneLine(c, locales.CockpitAnswerInPane(), fsSmall, 0).TextColor(pal.textFaint).Shrink(0)
		default:
			for _, o := range []string{"deny", "once"} {
				if !slices.Contains(opts, o) {
					continue
				}
				keys := ""
				if focused {
					keys = a.ckDecisionKey(o)
				}
				words := locales.NoteDeny()
				if o == "once" {
					words = locales.NoteAllow()
				}
				if inkButton(c, "bar-"+o, words, keys, o == "once" && !risky, pal) {
					a.barDecide(it, ag, o)
				}
			}
		}
	})
}

func (a *App) barKey(id string, mods ui.Modifiers, key ui.Key) bool {
	var decision string
	switch {
	case mods == chordOf(chAllow).mods && key == chordOf(chAllow).key:
		decision = "once"
	case mods == chordOf(chReject).mods && key == chordOf(chReject).key:
		decision = "deny"
	default:
		return false
	}
	s := a.sessionOfPane(id)
	if s == nil {
		return false
	}
	p := s.PaneByID(id)
	if p == nil {
		return false
	}
	it, ag, ok := a.decisionItem(p)
	if !ok {
		return false
	}
	pk := a.ck.peek
	if !pk.of(it.Host, id) {
		pk = nil
	}
	opts := a.ckOptions(it, pk)
	if !ckHeld(it) && pk != nil && pk.loading {
		opts = a.ckOptions(it, nil)
	}
	if !slices.Contains(opts, decision) {
		return false
	}
	a.barDecide(it, ag, decision)
	return true
}

func barAsk(it daemonclient.AttentionItem, pk *ckPeek) (string, string) {
	if tool, t, ok := ckAsk(it.Summary); ok && !strings.EqualFold(tool, it.Kind) {
		return locales.CockpitAllowTool(tool) + "?", t
	}
	if pk != nil {
		if verb, target := barAskLines(pk.lines); verb != "" {
			return verb, target
		}
	}
	if _, ask, ok := strings.Cut(it.Summary, ": "); ok && strings.HasSuffix(ask, "?") {
		return ask, ""
	}
	return "", ""
}

func barAskLines(lines []string) (string, string) {
	for i := 0; i+1 < len(lines); i++ {
		if tool, ok := strings.CutSuffix(strings.TrimSpace(lines[i]), " command"); ok && tool != "" && !strings.Contains(tool, " ") {
			return locales.CockpitAllowTool(tool) + "?", strings.TrimSpace(lines[i+1])
		}
	}
	for _, l := range lines {
		if l = strings.TrimSpace(l); strings.HasSuffix(l, "?") {
			return l, ""
		}
	}
	return "", ""
}

func inkButton(c *ui.Context, key, label, keys string, primary bool, pal *palette) bool {
	b := ui.ButtonBase(c.Key(key)).Height(32).Padding(0, sp3, 0, sp3).Gap(sp2).Radius(rControl).AlignItems(ui.Center).Shrink(0).Label(label)
	if keys != "" {
		b.Tooltip(label + " (" + keys + ")")
	}
	bg, fg := pal.control, pal.text
	if primary {
		bg, fg = pal.primBg, pal.primFg
	}
	switch {
	case b.Pressed() && primary:
		bg = awayFrom(bg, fg, roles.PressStep)
	case b.Pressed():
		bg = pressedQuiet(pal).Over(bg)
	case b.Hovered() && primary:
		bg = awayFrom(bg, fg, roles.HoverStep)
	case b.Hovered():
		bg = pal.controlHover
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: dPress})).TextColor(fg)
	b.Children(func() {
		ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).SingleLine()
		if keys != "" {
			ui.Text(c, keys).FontSize(fsCaption).FontWeight(wMedium).TextColor(fg.Alpha(0.55)).SingleLine()
		}
	})
	return b.Clicked()
}

func (a *App) barDecide(it daemonclient.AttentionItem, ag client.Agent, decision string) {
	ck := &a.ck
	if !ckHeld(it) {
		if pk := ck.peek; !pk.of(it.Host, ag.Window) || pk.loading {
			ck.barWait = ckBarWait{host: it.Host, window: ag.Window, key: ckShownKey(it), decision: decision}
			a.ckFetchPeek(ag, it)
			return
		}
	}
	ck.barWait = ckBarWait{}
	ck.fromBar = true
	a.ckDecide(it, ag, decision)
	ck.fromBar = false
}

func (a *App) barPeeked(host, window string) {
	w := a.ck.barWait
	if w.window == "" || w.window != window || !strings.EqualFold(w.host, host) {
		return
	}
	a.ck.barWait = ckBarWait{}
	for _, it := range a.ck.items {
		if it.Window == window && strings.EqualFold(it.Host, host) && ckShownKey(it) == w.key {
			a.barDecide(it, client.Agent{Session: it.Session, Window: it.Window, Name: it.Name, Host: it.Host}, w.decision)
			return
		}
	}
}
