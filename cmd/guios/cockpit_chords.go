package main

import (
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type chordID int

const (
	chAllow chordID = iota
	chAlways
	chReject
	chSettle
	chUndoSettle
	chSnooze
	chBoard
	chMail
	chFilter
	chTabPrev
	chTabNext
	chNewAgent
	chClaim
	chCardLeft
	chCardRight
	chAddCard
	chJudge
	chKeep
	chGroup
	chMark
	chMarkAll
)

type chord struct {
	id   chordID
	mods ui.Modifiers
	key  ui.Key
	list bool
}

var ckChords = []chord{
	{chAllow, ui.Cmd, ui.KeyEnter, true},
	{chAlways, ui.Cmd | ui.Alt, ui.KeyEnter, true},
	{chReject, ui.Cmd | ui.Shift, ui.KeyX, true},
	{chSettle, ui.Cmd, ui.KeyS, true},
	{chUndoSettle, ui.Cmd, ui.KeyU, true},
	{chSnooze, ui.Cmd | ui.Shift, ui.KeyH, true},
	{chBoard, ui.Cmd | ui.Shift, ui.KeyK, true},
	{chMail, ui.Cmd | ui.Shift, ui.KeyM, true},
	{chFilter, ui.Cmd, ui.KeyI, true},
	{chTabPrev, ui.Alt, ui.KeyBracketLeft, true},
	{chTabNext, ui.Alt, ui.KeyBracketRight, true},
	{chNewAgent, ui.Cmd | ui.Shift, ui.KeyN, false},
	{chClaim, ui.Cmd, ui.KeyE, false},
	{chCardLeft, ui.Alt | ui.Shift, ui.KeyLeft, false},
	{chCardRight, ui.Alt | ui.Shift, ui.KeyRight, false},
	{chAddCard, ui.Cmd, ui.KeyEnter, false},
	{chJudge, ui.Cmd | ui.Alt, ui.KeyJ, false},
	{chKeep, ui.Cmd | ui.Alt, ui.KeyK, false},
	{chGroup, ui.Cmd | ui.Alt, ui.KeyG, true},
	{chMark, ui.Cmd | ui.Alt, ui.KeyM, true},
	{chMarkAll, ui.Cmd | ui.Alt, ui.KeyA, true},
}

func chordOf(id chordID) chord {
	for _, c := range ckChords {
		if c.id == id {
			return c
		}
	}
	return chord{}
}

func chordHit(el ui.Element, id chordID) bool {
	c := chordOf(id)
	return el.Shortcut(c.mods, c.key)
}

func chordName(id chordID) string {
	c := chordOf(id)
	mac := runtime.GOOS == "darwin"
	cmd := c.mods&ui.Ctrl != 0 || c.mods&ui.Super != 0
	if mac {
		var b strings.Builder
		if c.mods&ui.Alt != 0 {
			b.WriteString("⌥")
		}
		if c.mods&ui.Shift != 0 {
			b.WriteString("⇧")
		}
		if cmd {
			b.WriteString("⌘")
		}
		return b.String() + chordKeyName(c.key)
	}
	var parts []string
	if cmd {
		parts = append(parts, "Ctrl")
	}
	if c.mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if c.mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	return strings.Join(append(parts, chordKeyName(c.key)), "+")
}

func chordKeyName(k ui.Key) string {
	switch k {
	case ui.KeyEnter:
		return "↵"
	case ui.KeyLeft:
		return "←"
	case ui.KeyRight:
		return "→"
	case ui.KeyBracketLeft:
		return "["
	case ui.KeyBracketRight:
		return "]"
	}
	if k >= ui.KeyA && k <= ui.KeyZ {
		return string(rune('A' + (k - ui.KeyA)))
	}
	return "?"
}

func chordWords(id chordID) string {
	switch id {
	case chAllow:
		return locales.CockpitAllowOnce()
	case chAlways:
		return locales.CockpitAllowAlways()
	case chReject:
		return locales.CockpitReject()
	case chSettle:
		return locales.CockpitSettle()
	case chUndoSettle:
		return locales.KeysUndoSettle()
	case chSnooze:
		return locales.CockpitSnooze()
	case chBoard:
		return locales.CockpitTabBoard()
	case chMail:
		return locales.CockpitMailForYou()
	case chFilter:
		return locales.KeysFilter()
	case chGroup:
		return locales.KeysGroup()
	case chMark:
		return locales.KeysMark()
	case chMarkAll:
		return locales.KeysMarkAll()
	case chTabPrev:
		return locales.KeysTabPrev()
	case chTabNext:
		return locales.KeysTabNext()
	case chNewAgent:
		return locales.ActionNewAgent()
	case chClaim:
		return locales.KeysGiveCard()
	case chCardLeft:
		return locales.KeysMoveCardLeft()
	case chCardRight:
		return locales.KeysMoveCardRight()
	case chAddCard:
		return locales.CockpitAddCard()
	case chJudge:
		return locales.CompareJudge()
	case chKeep:
		return locales.KeysKeepAttempt()
	}
	return ""
}
