package main

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type askWhat int

const (
	askOnce askWhat = iota
	askAlways
	askDeny
)

type ckQuestion struct {
	what        askWhat
	row         string
	item        string
	ask, target string
	mono, shell bool
	word        string
	decision    string
}

const ckTarget = "\x00"

func (a *App) ckAskFor(what askWhat) {
	ck := &a.ck
	r, ok := a.ckSelected()
	if !ok {
		return
	}
	q := &ckQuestion{what: what, row: r.key, ask: "", target: ""}
	command := ""
	if r.item != nil {
		q.item = ckShownKey(*r.item)
		command = r.item.Summary
		if tool, t, ok := ckAsk(command); ok && t != "" {
			q.shell = transcriptview.ShellTool(tool)
			command = t
			// The approval card shows the actual pane lines. The one-line
			// confirmation cannot represent an unheld heredoc faithfully.
			if q.shell && !ckHeld(*r.item) && diffview.HasHeredoc(t) {
				command, q.shell = tool, false
			}
		}
		command = ckClipMiddle(flat(command), 48)
	}
	name := ""
	if r.agent >= 0 {
		name = ck.agents[r.agent].Name
	} else if r.item != nil {
		name = r.item.Name
	}
	q.target = name
	switch what {
	case askOnce, askAlways, askDeny:
		if r.item == nil || !ckAnswerable(*r.item) {
			return
		}
		if what == askDeny && !a.ckCanReject() {
			return
		}
		q.target, q.mono = command, true
		q.decision = map[askWhat]string{askOnce: "once", askAlways: "always", askDeny: "deny"}[what]
		q.word = ckDecisionWords(q.decision)
		q.ask = map[askWhat]func(string) string{
			askOnce: locales.CockpitAskAllow, askAlways: locales.CockpitAskAllowAlways, askDeny: locales.CockpitAskReject,
		}[what](ckTarget)
	}
	ck.question = q
	ck.armed = ckArmed{}
}

func ckClipMiddle(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	head := (n - 1) / 2
	return string(r[:head]) + "…" + string(r[len(r)-(n-1-head):])
}

func (a *App) ckQuestionKeys(c *ui.Context, col ui.Element) bool {
	ck := &a.ck
	switch {
	case col.Shortcut(0, ui.KeyEnter):
		a.ckQuestionRun()
	case col.Shortcut(0, ui.KeyEscape):
		ck.question = nil
	default:
		if text, ok := typedText(col); ok {
			ck.question = nil
			if !a.ckProse(text) {
				a.toast(locales.CockpitKeysNeedAgent())
			}
		} else {
			if col.Shortcut(0, ui.KeyDown) || col.Shortcut(0, ui.KeyUp) || col.Shortcut(ui.Cmd, ui.KeyEnter) {
				ck.question = nil
			}
			return false
		}
	}
	c.Invalidate()
	return true
}

func (a *App) ckQuestionRun() {
	ck := &a.ck
	q := ck.question
	ck.question = nil
	if q == nil {
		return
	}
	r, ok := a.ckSelected()
	if !ok || r.key != q.row || q.item != "" && (r.item == nil || ckShownKey(*r.item) != q.item) {
		a.toast(locales.CockpitJustChanged())
		return
	}
	answer := func(decision string) {
		ck.confirmed = true
		a.ckAnswer(decision)
		ck.confirmed = false
	}
	switch q.what {
	case askOnce:
		answer("once")
	case askAlways:
		answer("always")
	case askDeny:
		answer("deny")
	}
}

func (a *App) ckAllowChord() {
	if ag, d, ok := a.ckDraftWaiting(); ok {
		a.sendReply(ag, d, true)
		return
	}
	r, ok := a.ckSelected()
	if !ok || r.item == nil || !ckAnswerable(*r.item) || ckIsQuestion(*r.item) {
		a.ck.nothingAt, a.ck.nothingOff = time.Now(), false
		a.ck.nothingQuestion = ok && r.item != nil && ckIsQuestion(*r.item)
		return
	}
	if !ckHeld(*r.item) && a.ckApprovalsOff(*r.item, a.ck.rowAgent(r)) {
		a.ck.nothingAt, a.ck.nothingQuestion, a.ck.nothingOff = time.Now(), false, true
		return
	}
	rules := r.item.Risk
	if !ckHeld(*r.item) && a.ck.peek != nil {
		rules = a.ck.peek.risk
	}
	if len(rules) > 0 {
		a.ckAskFor(askOnce)
		return
	}
	a.ck.confirmed = true
	a.ckAnswer("once")
	a.ck.confirmed = false
}

func (a *App) ckDraftWaiting() (client.Agent, *ckDraft, bool) {
	ag, ok := a.ckSelectedAgent()
	if !ok || ag.Window == "" || ag.Host != "" || a.ck.reply.asMail[ag.Key()] {
		return client.Agent{}, nil, false
	}
	d := a.draftFor(ag)
	if strings.TrimSpace(d.text) == "" && len(d.images) == 0 {
		return client.Agent{}, nil, false
	}
	return ag, d, true
}

func (a *App) ckQuestionLine(c *ui.Context, pal *palette) {
	q := a.ck.question
	if q == nil {
		return
	}
	before, after, _ := strings.Cut(q.ask, ckTarget)
	spans := []ui.Span{{Text: before, Color: pal.text, Weight: wSemibold}}
	t := ui.Span{Text: q.target, Color: pal.text, Weight: wSemibold}
	if q.mono {
		t.Font = a.termFamily()
		t.Weight = 0
	}
	if q.shell {
		for _, run := range a.commandRuns(c, pal, q.target, pal.text) {
			run.Font = t.Font
			spans = append(spans, run)
		}
	} else {
		spans = append(spans, t)
	}
	spans = append(spans, ui.Span{Text: after, Color: pal.text, Weight: wSemibold})
	ui.RichText(c, spans...).FontSize(fsSmall).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
	keyHint(c, pal, "↵", q.word)
	keyHint(c, pal, "Esc", locales.CommonCancel())
}

func ckIsQuestion(it daemonclient.AttentionItem) bool {
	return it.Kind == daemonclient.AttentionQuestion || it.Kind == daemonclient.AttentionAsk
}
