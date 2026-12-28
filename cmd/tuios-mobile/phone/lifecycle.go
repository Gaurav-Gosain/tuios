package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) snooze(r Row, ch snoozeChoice) {
	if r.Item == nil || !a.may(r.Machine, "write") {
		return
	}
	id := r.Item.ID
	p := ch.params(a.now())
	p["id"], p["action"] = id, "snooze"
	go func() {
		if _, err := a.B.Mark(r.Machine, p); err != nil {
			a.fail(r.Machine, "Not snoozed", err)
			return
		}
		a.offer("Snoozed "+r.Name()+" "+ch.words+".", func() error {
			_, err := a.B.Mark(r.Machine, map[string]any{"id": id, "action": "restore"})
			return err
		})
		a.B.Refresh()
	}()
}

func (a *App) wake(r Row) {
	if r.Item == nil || !a.may(r.Machine, "write") {
		return
	}
	id := r.Item.ID
	go func() {
		if _, err := a.B.Mark(r.Machine, map[string]any{"id": id, "action": "wake"}); err != nil {
			a.fail(r.Machine, "Not woken", err)
			return
		}
		a.Toast("Woke " + r.Name() + ".")
		a.B.Refresh()
	}()
}

func (a *App) dismiss(r Row) {
	if r.Item == nil || !a.may(r.Machine, "write") {
		return
	}
	it := *r.Item
	key, at := "", int64(0)
	if ag := r.Agent; ag != nil && it.Window != "" {
		key, at = stateKey(r.Machine, ag.Session, ag.Window), ag.StateAt
	}
	go func() {
		if err := a.B.Dismiss(r.Machine, it.ID); err != nil {
			a.fail(r.Machine, "Not dismissed", err)
			return
		}
		a.later(func() {
			if key != "" {
				a.dismissed[key] = at
			}
		})
		if it.Kind == dc.AttentionAsk || it.Kind == dc.AttentionOutbox {
			a.Toast("Dismissed " + r.Name() + ".")
		} else {
			a.offer("Dismissed "+r.Name()+".", func() error {
				_, err := a.B.Mark(r.Machine, map[string]any{"id": it.ID, "action": "restore"})
				if err == nil && key != "" {
					a.later(func() { delete(a.dismissed, key) })
				}
				return err
			})
		}
		a.B.Refresh()
	}()
}

func (a *App) hidden(r Row) bool {
	if r.Item != nil {
		v := a.asks[r.Key()]
		return v != nil && v.done != "" && v.sig == askSig(r)
	}
	if r.Agent == nil {
		return false
	}
	at, ok := a.dismissed[stateKey(r.Machine, r.Agent.Session, r.Agent.Window)]
	return ok && at == r.Agent.StateAt
}

func (a *App) itemActions(r Row, leave func()) {
	it := r.Item
	snooze := appui.Snoozable(it) && !heldItem(it)
	wake := it != nil && it.SnoozedUntil != 0
	dismiss := canDismiss(it)
	if !snooze && !wake && !dismiss {
		return
	}
	pick := ui.NewSignal(false)
	run := func(fn func()) func() {
		return func() {
			if a.may(r.Machine, "write") {
				fn()
				leave()
			}
		}
	}
	half := a.half("Dismiss")
	row(s.Gap(10), s.Wrap(true)).Children(func() {
		if snooze {
			button("Snooze", lookQuiet, func() {
				if a.may(r.Machine, "write") {
					pick.Set(true)
				}
			}).Style(half)
		}
		if wake {
			button("Wake", lookQuiet, run(func() { a.wake(r) })).Style(half)
		}
		if dismiss {
			button("Dismiss", lookQuiet, run(func() { a.dismiss(r) })).Style(half)
		}
	})
	a.sheet(pick, "Snooze for how long?", 0.78, func() {
		for _, ch := range snoozeChoices {
			if ch.params(a.now())["until_change"] != nil && it.Window == "" {
				continue
			}
			button(ch.label, lookPlain, func() {
				pick.Set(false)
				a.snooze(r, ch)
				leave()
			})
		}
	})
}
