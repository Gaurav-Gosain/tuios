package main

import (
	"slices"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/ui"
)

const (
	switchWait  = 2 * time.Second
	scratchWait = 5 * time.Second
	replyWait   = time.Second
	landWait    = time.Second
)

type keyOwner struct {
	holds    []keyHold
	mu       sync.Mutex
	queue    []heldKey
	ref      ui.Handle
	phase    koPhase
	landAt   time.Time
	acting   int
	actAt    time.Time
	sheetAt  time.Time
	reply    bool
	seen     string
	pass     int
	sink     bool
	kept     [32]uint64
	keptN    int
	asked    []string
	has      keyTarget
	boxHas   bool
	listHad  bool
	paneGone bool
}

type koPhase uint8

const (
	koIdle koPhase = iota
	koHolding
	koActing
	koOwned
	koLanding
)

func (p koPhase) String() string {
	return [...]string{"idle", "holding", "acting", "owned", "landing"}[p]
}

func (a *App) koSet(next koPhase, why string) {
	ko := &a.ko
	if next == ko.phase {
		return
	}
	keyAudit("phase", ko.phase.String()+">"+next.String(), why)
	if next == koLanding || next == koOwned {
		ko.landAt = time.Now()
		ko.asked = ko.asked[:0]
	}
	if next == koIdle {
		ko.paneGone = false
	}
	ko.phase = next
}

type keyHold struct {
	why   string
	until time.Time
	ready func() bool
}

type heldKey struct {
	mods ui.Modifiers
	key  ui.Key
	text string
	seq  uint64
	slot bool
	pane string
	at   time.Time
}

const slotWait = 200 * time.Millisecond

type keyTarget struct {
	pane                string
	reply, list, viewer bool
	sheet               string
}

func (a *App) holdKeys(why string, wait time.Duration, ready func() bool) {
	ko := &a.ko
	ko.holds = slices.DeleteFunc(ko.holds, func(h keyHold) bool { return h.why == why })
	ko.holds = append(ko.holds, keyHold{why: why, until: time.Now().Add(wait), ready: ready})
	if ko.acting == 0 {
		a.koSet(koHolding, why)
	}
	keyAudit("hold", why, auditCaller())
	if a.tryLand() {
		return
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) tryLand() bool {
	ko := &a.ko
	if ko.acting > 0 {
		return false
	}
	now := time.Now()
	for _, h := range ko.holds {
		if !h.ready() && now.Before(h.until) && !a.keysOwned() {
			return false
		}
	}
	t := a.keyTarget()
	if t != ko.has || a.slotWaits(now) {
		return false
	}
	ko.holds = nil
	a.koSet(koIdle, "land at once")
	ko.ref.CancelFocus()
	a.replayKeys(t)
	return true
}

func (a *App) moveKeys(why string) {
	a.holdKeys(why, 0, func() bool { return true })
}

func (a *App) keysHeld() bool {
	ko := &a.ko
	return len(ko.holds) > 0 || ko.phase != koIdle || ko.acting > 0 || len(ko.queue) > 0
}

func (a *App) ownKey(pane string, ev ui.InputEvent) bool {
	if a.viewerBlocks(pane) {
		return true
	}
	if !a.keysPending(pane) {
		return false
	}
	return a.takeKey(pane, ev)
}

func (a *App) takeKey(pane string, ev ui.InputEvent) bool {
	mods, key := ev.Mods, ev.Key
	k := heldKey{mods: mods, key: key, seq: ev.Seq}
	switch {
	case key == ui.KeySpace && mods&^ui.Shift == 0:
		k.text = " "
	case typesText(mods, key):
		k.text = keyText(mods, key)
	}
	if _, named := keyString(mods, key); k.text == "" && !named {
		if pane != "" {
			a.keepKey(heldKey{slot: true, pane: pane, at: time.Now()})
		}
		return false
	}
	a.keepKey(k)
	return true
}

func (a *App) ownText(pane string, ev ui.InputEvent) bool {
	if a.viewerBlocks(pane) {
		return true
	}
	if ev.Text == "" || !a.keysPending(pane) {
		return false
	}
	a.keepKey(heldKey{text: ev.Text, seq: ev.Seq})
	return true
}

func (a *App) actStart(action string) {
	ko := &a.ko
	ko.acting++
	ko.actAt = time.Now()
	keyAudit("act", action, strconv.Itoa(ko.acting))
	a.koSet(koActing, action)
}

func (a *App) actDone(action string) {
	ko := &a.ko
	ko.acting = max(ko.acting-1, 0)
	keyAudit("acted", action, strconv.Itoa(ko.acting))
	if settingsActions[action] {
		a.dropKeptSince(ko.actAt, "settings")
	}
	if a.keysOwned() && ko.sheetAt.IsZero() {
		ko.sheetAt = ko.actAt
	}
	a.moveKeys("act")
}

var settingsActions = map[string]bool{"prefix_settings": true, "prefix_keybinds": true, "prefix_agents_settings": true}

func (a *App) dropKeptSince(t time.Time, why string) {
	ko := &a.ko
	ko.mu.Lock()
	var gone []heldKey
	ko.queue = slices.DeleteFunc(ko.queue, func(k heldKey) bool {
		if !k.at.Before(t) {
			gone = append(gone, k)
			return true
		}
		return false
	})
	ko.mu.Unlock()
	for _, k := range gone {
		keyAudit("drop", k.name(), why)
	}
}

func (a *App) keysPending(pane string) bool {
	ko := &a.ko
	if !a.keysHeld() {
		return false
	}
	if ko.acting > 0 || len(ko.queue) > 0 {
		return true
	}
	for _, h := range ko.holds {
		if !h.ready() && time.Now().Before(h.until) {
			return true
		}
	}
	return a.keyTarget().pane != pane
}

func (a *App) fillSlot(pane string, p []byte) bool {
	if _, ok := typedKey(p); !ok {
		return false
	}
	ko := &a.ko
	ko.mu.Lock()
	defer ko.mu.Unlock()
	for i := range ko.queue {
		if k := &ko.queue[i]; k.slot && k.pane == pane {
			k.slot, k.text = false, string(p)
			a.update(func() {})
			return true
		}
	}
	return false
}

func (a *App) keepKey(k heldKey) {
	if k.at.IsZero() {
		k.at = time.Now()
	}
	a.ko.mu.Lock()
	if k.seq != 0 && slices.Contains(a.ko.kept[:], k.seq) {
		a.ko.mu.Unlock()
		keyAudit("copy", k.name(), seqNote(k.seq))
		return
	}
	if k.seq != 0 {
		a.ko.kept[a.ko.keptN%len(a.ko.kept)] = k.seq
		a.ko.keptN++
	}
	a.ko.queue = append(a.ko.queue, k)
	a.ko.mu.Unlock()
	keyAudit("keep", k.name(), seqNote(k.seq))
	if !k.slot && a.tryLand() {
		return
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) keyOwnerView(c *ui.Context) {
	ko := &a.ko
	a.focusPrev, a.focusNow = a.focusNow, ""
	if auditCaller() != "" {
		a.auditFocus(c)
	}
	ko.has = keyTarget{}
	ko.boxHas = a.ck.open && a.ck.reply.box.FocusWithin(c)
	switch {
	case a.ck.fleetFocus.FocusWithin(c):
		ko.listHad = true
	case a.ck.open || !a.keysHeld():
		ko.listHad = false
	}

	if t := a.keyTarget(); !ko.ref.Focused(c) {
		if ref := a.targetRef(t); ref != nil && ref.FocusWithin(c) {
			ko.has = t
		}
	}
	ko.sink = false
	ko.pass++
	if !a.keysHeld() {
		return
	}
	if len(ko.holds) == 0 && ko.acting == 0 && ko.phase != koLanding && ko.phase != koOwned && !a.keysOwned() {
		a.koSet(koLanding, "kept")
	}
	now := time.Now()
	ko.holds = slices.DeleteFunc(ko.holds, func(h keyHold) bool {
		done := h.ready() || now.After(h.until)
		if done {
			keyAudit("done", h.why, "")
		}
		return done
	})
	ko.sink = true
	owned := a.keysOwned()
	if owned {
		if ko.sheetAt.IsZero() {
			ko.sheetAt = now
		}
		if ko.acting == 0 {
			a.koSet(koOwned, a.keyTarget().String())
			a.landBeforeSheet()
		}
	} else {
		ko.sheetAt = time.Time{}
	}
	if len(ko.holds) > 0 && !owned || ko.acting > 0 {
		if ko.acting > 0 {
			a.koSet(koActing, "frame")
		} else {
			a.koSet(koHolding, "frame")
		}
		next := now.Add(landWait)
		for _, h := range ko.holds {
			if h.until.Before(next) {
				next = h.until
			}
		}
		c.After(max(next.Sub(now), 16*time.Millisecond))
		if !ko.ref.Focused(c) && !a.tk.live() {
			ko.ref.Focus()
		}
		return
	}
	if ko.phase != koLanding && !owned {
		a.koSet(koLanding, "done")
		ko.ref.CancelFocus()
	}
	t := a.keyTarget()
	ref := a.targetRef(t)
	if t.reply && ref != nil && !ref.FocusWithin(c) {
		a.replyEarly()
	}
	if t.sheet != "" && t.sheet != "other" {
		if !a.sheetBuilt(t.sheet) && now.Sub(ko.landAt) < landWait {
			c.After(16 * time.Millisecond)
			return
		}
		ko.holds = nil
		a.replayKeys(t)
		if !ref.FocusWithin(c) && now.Sub(ko.landAt) < landWait {
			ref.Focus()
			c.After(16 * time.Millisecond)
			return
		}
		ko.asked = ko.asked[:0]
		a.koSet(koIdle, "sheet")
		c.Invalidate()
		return
	}
	if ref != nil && !ref.FocusWithin(c) && now.Sub(ko.landAt) < landWait || a.slotWaits(now) {
		if ref != nil && !ref.FocusWithin(c) {
			ref.Focus()
			if t.pane != "" && !slices.Contains(ko.asked, t.pane) {
				ko.asked = append(ko.asked, t.pane)
			}
		}
		c.After(16 * time.Millisecond)
		return
	}
	ko.asked = ko.asked[:0]
	a.koSet(koIdle, "land")
	if owned {
		ko.holds = nil
	}
	a.replayKeys(t)
	c.Invalidate()
}

func (a *App) landBeforeSheet() {
	ko := &a.ko
	ko.mu.Lock()
	var early []heldKey
	n := 0
	for _, k := range ko.queue {
		if k.slot || !k.at.Before(ko.sheetAt) {
			break
		}
		n++
	}
	if n > 0 {
		early = slices.Clone(ko.queue[:n])
		ko.queue = slices.Delete(ko.queue, 0, n)
	}
	ko.mu.Unlock()
	if n == 0 {
		return
	}
	t := a.paneTarget()
	keyAudit("land", t.String(), strconv.Itoa(n)+" before the sheet")
	if t.pane != "" {
		a.replayPane(t.pane, early)
	}
}

func (a *App) slotWaits(now time.Time) bool {
	ko := &a.ko
	ko.mu.Lock()
	defer ko.mu.Unlock()
	for _, k := range ko.queue {
		if k.slot && now.Sub(k.at) < slotWait {
			return true
		}
	}
	return false
}

func (a *App) keySink(c *ui.Context) {
	ko := &a.ko
	if !ko.sink {
		return
	}
	sink := ui.Column(c.Key("key-sink")).Absolute().Width(0).Height(0).Focusable().FocusRing(false).Bind(&ko.ref)
	sink.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputKeyDown:
			return a.takeKey("", ev)
		case ui.InputText:
			a.keepKey(heldKey{text: ev.Text, seq: ev.Seq})
			return true
		}
		return false
	})
	sink.TextCaret(ui.Rect{})
	a.catchListKeys(c)
}

func (a *App) catchListKeys(c *ui.Context) {
	if a.ck.open || !a.keysHeld() || a.keysOwned() || !a.ko.listHad && !a.ko.paneGone {
		return
	}
	for _, k := range proseKeys {
		for _, shift := range []bool{true, false} {
			m := ui.Modifiers(0)
			if shift {
				m = ui.Shift
			}
			if !c.Shortcut(m, k) {
				continue
			}
			h := heldKey{mods: m, key: k, seq: c.ShortcutSeq()}
			if r := keyRune(ckKey{key: k, shift: shift}); r != 0 {
				h.text = string(r)
			}
			a.keepKey(h)
			break
		}
	}
	for _, k := range listKeys {
		if c.Shortcut(k.mods, k.key) {
			a.keepKey(heldKey{mods: k.mods, key: k.key, seq: c.ShortcutSeq()})
		}
	}
}

func (a *App) keyTarget() keyTarget {
	if a.keysOwned() {
		name := a.sheetName()
		if name == "" {
			name = "other"
		}
		return keyTarget{sheet: name}
	}
	return a.paneTarget()
}

func (a *App) paneTarget() keyTarget {
	if q := &a.quick; q.drop {
		if p := scratchPane(a.session(q.session)); p != nil {
			return keyTarget{pane: p.ID}
		}
		return keyTarget{}
	}
	if p := shownPopup(a.workSession()); p != nil {
		if p.Surface != "" {
			return keyTarget{pane: "popup-panel"}
		}
		return keyTarget{pane: p.ID}
	}
	if a.ck.open {
		if a.ko.reply && a.ck.reply.boxDraft != nil {
			return keyTarget{reply: true}
		}
		return keyTarget{list: true}
	}
	if s := a.session(a.selected); s != nil {
		pane := a.focusOf(s)
		if a.viewerBlocks(pane) || pane == "" && a.viewOf(s) != nil {
			return keyTarget{viewer: true}
		}
		return keyTarget{pane: pane}
	}
	return keyTarget{}
}

func (a *App) targetRef(t keyTarget) *ui.Handle {
	switch {
	case t.viewer:
		return a.paneRef("side-card")
	case t.sheet == "other":
		return nil
	case t.sheet == "confirm":
		return &a.sf.cancel
	case t.sheet != "":
		return &a.sf.ref
	case t.reply:
		return &a.ck.reply.box
	case t.list:
		return &a.ck.fleetFocus
	case t.pane != "":
		return a.paneRef(t.pane)
	}
	return nil
}

func (a *App) replyEarly() {
	ko := &a.ko
	ko.mu.Lock()
	q := slices.DeleteFunc(ko.queue, func(k heldKey) bool { return k.slot })
	ko.queue = nil
	ko.mu.Unlock()
	if len(q) == 0 {
		return
	}
	keyAudit("early", "reply", strconv.Itoa(len(q))+" "+a.ck.reply.boxAgent.Name)
	a.replayReply(q)
}

func (a *App) replayKeys(t keyTarget) {
	ko := &a.ko
	ko.mu.Lock()
	q := slices.DeleteFunc(ko.queue, func(k heldKey) bool { return k.slot })
	ko.queue = nil
	ko.mu.Unlock()
	if t.sheet != "" && len(q) == 0 {
		return
	}
	ko.reply = false
	note := strconv.Itoa(len(q))
	if t.reply {
		note += " " + a.ck.reply.boxAgent.Name
	}
	keyAudit("land", t.String(), note)
	switch {
	case t.viewer:
		return
	case t.sheet != "":
		a.replaySheet(t.sheet, q)
	case t.reply:
		a.replayReply(q)
	case t.list:
		a.replayList(q)
	default:
		a.replayPane(t.pane, q)
	}
}

func (a *App) replayPane(pane string, q []heldKey) {
	t := a.termFor(pane)
	var g *gated
	if e := a.terms[pane]; e != nil {
		g = e.gate
	}
	send := func(b []byte) {
		switch {
		case t == nil && pane == "":
			keyAudit("drop", string(b), "no pane")
		case t == nil:
			if len(a.early[pane])+len(b) <= typeaheadMax {
				if a.early == nil {
					a.early = map[string][]byte{}
				}
				a.early[pane] = append(a.early[pane], b...)
			} else {
				keyAudit("drop", string(b), "no terminal")
			}
		case g != nil:
			g.sendPast(t, b)
		default:
			t.Send(b)
		}
	}
	var run []byte
	flush := func() {
		if len(run) > 0 {
			send(run)
			run = nil
		}
	}
	defer flush()
	for i, k := range q {
		acting := a.ko.acting
		var took bool
		if k.text != "" {
			took = a.takeTyped([]byte(k.text))
		} else {
			took = a.keyDown(pane, k.mods, k.key)
		}
		if !took {
			if k.text != "" {
				run = append(run, k.text...)
			} else if b := switchKeyBytes(k.mods, k.key); b != nil {
				run = append(run, b...)
			}
			continue
		}
		flush()
		if a.ko.acting > acting && i+1 < len(q) {
			a.ko.mu.Lock()
			a.ko.queue = append(slices.Clone(q[i+1:]), a.ko.queue...)
			a.ko.mu.Unlock()
			return
		}
	}
}

func (a *App) replayList(q []heldKey) {
	for i, k := range q {
		if k.text == "" {
			if !a.listKey(k.mods, k.key) && !a.chordKey(k.mods, k.key) {
				keyAudit("drop", k.name(), "list")
			}
			continue
		}
		if !a.ckProse(k.text) {
			continue
		}
		a.ko.mu.Lock()
		a.ko.queue = append(a.ko.queue, q[i+1:]...)
		a.ko.mu.Unlock()
		return
	}
}

func (a *App) replayReply(q []heldKey) {
	r := &a.ck.reply
	ag, d := r.boxAgent, r.boxDraft
	if d == nil {
		return
	}
	for _, k := range q {
		switch {
		case k.text != "":
			if !d.sending {
				d.text += k.text
			}
		case k.key == ui.KeyBackspace && k.mods == 0:
			if _, n := utf8.DecodeLastRuneInString(d.text); n > 0 {
				d.text = d.text[:len(d.text)-n]
			}
		case k.key == ui.KeyEnter && k.mods == ui.Shift:
			d.text += "\n"
		default:
			text := d.text
			if took, set := a.replyKey(ag, d, r.boxMail, k.mods, k.key, &text); took {
				if set {
					d.text = text
				}
			} else {
				keyAudit("drop", k.name(), "reply")
			}
		}
	}
	if len(q) > 0 {
		r.toEnd = true
	}
}

func keyText(mods ui.Modifiers, key ui.Key) string {
	shift := mods&ui.Shift != 0
	switch {
	case key == ui.KeySpace:
		return " "
	case key >= ui.KeyA && key <= ui.KeyZ:
		r := rune('a' + int(key-ui.KeyA))
		if shift {
			r -= 'a' - 'A'
		}
		return string(r)
	}
	c := usChars[key]
	if shift {
		return c[1]
	}
	return c[0]
}

var auditCaller = func() string { return "" }

var keyAudit = func(ev, what, note string) {}

func switchKeyBytes(mods ui.Modifiers, key ui.Key) []byte {
	name, ok := keyString(mods, key)
	if !ok {
		return nil
	}
	switch name {
	case "enter":
		return []byte{'\r'}
	case "tab":
		return []byte{'\t'}
	case "esc":
		return []byte{0x1b}
	case "backspace":
		return []byte{0x7f}
	case "up":
		return []byte("\x1b[A")
	case "down":
		return []byte("\x1b[B")
	case "right":
		return []byte("\x1b[C")
	case "left":
		return []byte("\x1b[D")
	case "home":
		return []byte("\x1b[H")
	case "end":
		return []byte("\x1b[F")
	case "delete":
		return []byte("\x1b[3~")
	}
	return keyBytes(name)
}

func (k heldKey) name() string {
	if k.text != "" {
		return k.text
	}
	if s, ok := keyString(k.mods, k.key); ok {
		return s
	}
	return "?"
}

func (t keyTarget) String() string {
	switch {
	case t.viewer:
		return "viewer"
	case t.reply:
		return "reply"
	case t.list:
		return "list"
	case t.pane != "":
		return "pane " + t.pane
	case t.sheet != "":
		return "sheet " + t.sheet
	}
	return "none"
}

func (a *App) auditFocus(c *ui.Context) {
	at := "other"
	switch {
	case a.ko.ref.Focused(c):
		at = "sink"
	case a.ck.reply.box.FocusWithin(c):
		at = "reply"
	case a.ck.fleetFocus.FocusWithin(c):
		at = "list"
	default:
		for id := range a.terms {
			if a.paneRef(id).FocusWithin(c) {
				at = "pane " + id
			}
		}
	}
	if at != a.ko.seen {
		a.ko.seen = at
		keyAudit("focus", at, "")
	}
}

func seqNote(seq uint64) string {
	if seq == 0 {
		return ""
	}
	return "seq " + strconv.FormatUint(seq, 10)
}

func (a *App) ownerAsked(pane string) bool {
	return a.ko.phase == koLanding && slices.Contains(a.ko.asked, pane)
}

func (a *App) paneGoes(id string, always bool) {
	if id == "" || !always && id != a.focusPrev && id != a.focusNow {
		return
	}
	a.ko.paneGone = true
	keyAudit("gone", id, "")
	a.moveKeys("gone")
}
