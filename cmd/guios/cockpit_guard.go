package main

import (
	"strconv"

	"github.com/Gaurav-Gosain/mygo/ui"
)

type ckKey struct {
	key   ui.Key
	shift bool
}

var proseKeys = []ui.Key{
	ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG, ui.KeyH, ui.KeyI, ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM,
	ui.KeyN, ui.KeyO, ui.KeyP, ui.KeyQ, ui.KeyR, ui.KeyS, ui.KeyT, ui.KeyU, ui.KeyV, ui.KeyW, ui.KeyX, ui.KeyY, ui.KeyZ,
	ui.Key0, ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9,
	ui.KeySpace, ui.KeyComma, ui.KeyPeriod, ui.KeyMinus, ui.KeyQuote, ui.KeySlash, ui.KeySemicolon, ui.KeyEqual, ui.KeyBackquote,
	ui.KeyBracketLeft, ui.KeyBracketRight, ui.KeyBackslash,
}

var keyRunes = map[ui.Key][2]rune{
	ui.Key0: {'0', ')'}, ui.Key1: {'1', '!'}, ui.Key2: {'2', '@'}, ui.Key3: {'3', '#'}, ui.Key4: {'4', '$'},
	ui.Key5: {'5', '%'}, ui.Key6: {'6', '^'}, ui.Key7: {'7', '&'}, ui.Key8: {'8', '*'}, ui.Key9: {'9', '('},
	ui.KeySpace: {' ', ' '}, ui.KeyComma: {',', '<'}, ui.KeyPeriod: {'.', '>'}, ui.KeyMinus: {'-', '_'},
	ui.KeyQuote: {'\'', '"'}, ui.KeySlash: {'/', '?'}, ui.KeySemicolon: {';', ':'}, ui.KeyEqual: {'=', '+'},
	ui.KeyBackquote: {'`', '~'}, ui.KeyBracketLeft: {'[', '{'}, ui.KeyBracketRight: {']', '}'},
	ui.KeyBackslash: {'\\', '|'},
}

func keyRune(k ckKey) rune {
	if k.key >= ui.KeyA && k.key <= ui.KeyZ {
		r := 'a' + rune(k.key-ui.KeyA)
		if k.shift {
			r -= 'a' - 'A'
		}
		return r
	}
	if rs, ok := keyRunes[k.key]; ok {
		if k.shift {
			return rs[1]
		}
		return rs[0]
	}
	return 0
}

func takeProse(el ui.Element) (ckKey, bool) {
	for _, k := range proseKeys {
		if el.Shortcut(ui.Shift, k) {
			return ckKey{key: k, shift: true}, true
		}
		if el.Shortcut(0, k) {
			return ckKey{key: k}, true
		}
	}
	return ckKey{}, false
}

func typedText(el ui.Element) (string, bool) {
	k, ok := takeProse(el)
	if !ok {
		return "", false
	}
	if r := keyRune(k); r != 0 {
		return string(r), true
	}
	return "", false
}

func listMove(el ui.Element) (d int, to int, ok bool) {
	key := func(m ui.Modifiers, k ui.Key) bool { return el.Shortcut(m, k) }
	switch {
	case key(0, ui.KeyDown), key(0, ui.KeyTab):
		return 1, 0, true
	case key(0, ui.KeyUp), key(ui.Shift, ui.KeyTab):
		return -1, 0, true
	case key(0, ui.KeyPageDown):
		return 8, 0, true
	case key(0, ui.KeyPageUp):
		return -8, 0, true
	case key(0, ui.KeyHome):
		return 0, -1, true
	case key(0, ui.KeyEnd):
		return 0, 1, true
	}
	return 0, 0, false
}

func (a *App) ckProse(text string) bool {
	ck := &a.ck
	ag, ok := a.ckSelectedAgent()
	if !ok || ag.Window == "" || ag.Host != "" {
		return false
	}
	if ck.stacked {
		ck.stackFocus = true
	}
	a.toReply("", text)
	return true
}

func (a *App) toReply(key, text string) {
	r := &a.ck.reply
	if a.replyNow(key, text) {
		return
	}
	a.ko.reply = true
	from := a.ko.pass
	a.holdKeys("reply", replyWait, func() bool {
		if a.ko.pass < from+2 {
			return false
		}
		want := key
		if want == "" {
			ag, ok := a.ckSelectedAgent()
			if !ok {
				return true
			}
			want = ag.Key()
		}
		return r.boxDraft != nil && r.boxAgent.Key() == want
	})
	a.keepKey(heldKey{text: text})
}

func (a *App) replyNow(key, text string) bool {
	r := &a.ck.reply
	d := r.boxDraft
	if !a.ck.open || d == nil || !a.ko.boxHas || a.keysHeld() {
		return false
	}
	want := key
	if want == "" {
		ag, ok := a.ckSelectedAgent()
		if !ok {
			return false
		}
		want = ag.Key()
	}
	if r.boxAgent.Key() != want {
		return false
	}
	if !d.sending {
		d.text += text
	}
	r.toEnd = true
	keyAudit("now", "reply", strconv.Quote(text)+" "+r.boxAgent.Name)
	return true
}

func (a *App) keysOwned() bool {
	ck := &a.ck
	switch {
	case ck.spawn != nil && ck.spawn.open,
		ck.cmp != nil,
		a.pal.open,
		a.nav.open,
		a.go2.open,
		a.fw.open,
		a.help.open,
		a.prompt != nil && a.prompt.open,
		a.confirm != nil && a.confirm.open,
		a.pluginDialogOpen(),
		a.wtAsk != nil && a.wtAsk.open,
		a.picker.open,
		a.renaming != "" || a.renamingProject != "",
		ck.reasonFor != "",
		ck.tabs.board != nil && ck.tabs.board.adding >= 0,
		ck.view == viewMail && ck.tabs.mail != nil && ck.tabs.mail.replyTo != 0:
		return true
	}
	return false
}

func (a *App) ownedKeys(el ui.Element) bool {
	if !a.keysOwned() {
		return false
	}
	if el.Shortcut(0, ui.KeyEscape) && a.ck.spawn != nil && a.ck.spawn.open {
		a.spawnClose()
	}
	return true
}

func keysRing(el ui.Element, on bool, pal *palette, radius float32) {
	if !on {
		return
	}
	col := pal.accent
	el.DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Stroke(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, col, radius, 2)
	})
}
