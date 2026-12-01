package main

import (
	"slices"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/ui"
)

type sheetField struct {
	name   string
	pass   int
	ref    ui.Handle
	toEnd  bool
	enter  bool
	cancel ui.Handle
	cpass  int
	answer ui.Key
}

func (a *App) sheetName() string {
	switch {
	case a.confirm != nil && a.confirm.open:
		return "confirm"
	case a.prompt != nil && a.prompt.open:
		return "prompt"
	case a.wtAsk != nil && a.wtAsk.open:
		return "branch"
	case a.pal.open:
		return "palette"
	case a.help.open:
		return "help"
	}
	return ""
}

func (a *App) sheetInput(name string, in ui.Element) bool {
	if a.sheetName() != name {
		return false
	}
	sf := &a.sf
	in.Bind(&sf.ref)
	sf.name, sf.pass = name, a.ko.pass
	if sf.toEnd {
		sf.toEnd = false
		if v := a.sheetValue(name); v != nil {
			n := utf8.RuneCountInString(*v)
			in.SetTextSelection(n, n)
		}
	}
	enter := sf.enter
	sf.enter = false
	return enter
}

func (a *App) sheetBuilt(name string) bool {
	if name == "confirm" {
		return a.sf.cpass >= a.ko.pass-1
	}
	return a.sf.name == name && a.sf.pass >= a.ko.pass-1
}

func (a *App) sheetValue(name string) *string {
	switch name {
	case "prompt":
		if a.prompt != nil {
			return &a.prompt.value
		}
	case "branch":
		if a.wtAsk != nil {
			return &a.wtAsk.branch
		}
	case "palette":
		return &a.pal.query
	case "help":
		return &a.help.query
	}
	return nil
}

func (a *App) replaySheet(name string, q []heldKey) {
	if name == "confirm" {
		a.replayConfirm(q)
		return
	}
	v := a.sheetValue(name)
	if v == nil || !a.sheetBuilt(name) {
		for _, k := range q {
			keyAudit("drop", k.name(), "sheet "+name)
		}
		return
	}
	wrote := false
	for _, k := range q {
		switch {
		case k.text != "":
			if name == "prompt" && !a.prompt.selected {
				a.prompt.selected = true
				*v = ""
			}
			*v += k.text
			wrote = true
		case k.key == ui.KeyBackspace && k.mods == 0:
			if _, n := utf8.DecodeLastRuneInString(*v); n > 0 {
				*v = (*v)[:len(*v)-n]
				wrote = true
			}
		case k.key == ui.KeyEnter && k.mods == 0 && name != "help":
			a.sf.enter = true
		case name == "palette" && k.mods == 0 && (k.key == ui.KeyDown || k.key == ui.KeyUp):
			d := 1
			if k.key == ui.KeyUp {
				d = -1
			}
			a.paletteStep(d, len(a.paletteRanked()))
		default:
			keyAudit("drop", k.name(), "sheet "+name)
		}
	}
	if wrote {
		a.sf.toEnd = true
		if name == "palette" {
			a.pal.index, a.pal.reveal = 0, true
		}
	}
}

func (a *App) replayConfirm(q []heldKey) {
	keep := func(rest []heldKey) {
		if len(rest) == 0 {
			return
		}
		a.ko.mu.Lock()
		a.ko.queue = append(slices.Clone(rest), a.ko.queue...)
		a.ko.mu.Unlock()
	}
	if a.sf.answer != 0 {
		keep(q)
		return
	}
	for i, k := range q {
		if k.text == "" && k.mods == 0 && (k.key == ui.KeyEnter || k.key == ui.KeyEscape) {
			a.sf.answer = k.key
			keep(q[i+1:])
			return
		}
		keyAudit("drop", k.name(), "sheet confirm")
	}
}

func (a *App) confirmKeys(cancel ui.Element) ui.Key {
	sf := &a.sf
	cancel.Bind(&sf.cancel)
	sf.cpass = a.ko.pass
	k := sf.answer
	sf.answer = 0
	return k
}
