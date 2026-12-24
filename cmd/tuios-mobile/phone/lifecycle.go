package phone

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type snoozeChoice struct {
	label, words string
	params       func(now time.Time) map[string]any
}

var snoozeChoices = []snoozeChoice{
	{"15 minutes", "for 15 minutes", func(time.Time) map[string]any {
		return map[string]any{"for_ms": (15 * time.Minute).Milliseconds()}
	}},
	{"1 hour", "for an hour", func(time.Time) map[string]any {
		return map[string]any{"for_ms": time.Hour.Milliseconds()}
	}},
	{"Tomorrow 9:00", "until 9:00 tomorrow", func(now time.Time) map[string]any {
		y, mo, d := now.Date()
		return map[string]any{"until": time.Date(y, mo, d+1, 9, 0, 0, 0, now.Location()).UnixMilli()}
	}},
	{"Until it changes", "until it changes", func(time.Time) map[string]any {
		return map[string]any{"until_change": true}
	}},
}

const undoWindow = 10 * time.Second

type undoOffer struct {
	text string
	at   time.Time
	run  func() error
}

func (a *App) offer(text string, undo func() error) {
	a.pending <- func() {
		a.undo = &undoOffer{text: text, at: a.now(), run: undo}
		a.toast = ""
	}
	a.redraw()
}

func (a *App) runUndo() {
	u := a.undo
	a.undo = nil
	if u == nil || u.run == nil {
		return
	}
	go func() {
		if err := u.run(); err != nil {
			a.Toast("Not undone: " + err.Error())
			return
		}
		a.Toast("Undone.")
		a.B.Refresh()
	}()
}

func (a *App) snooze(r Row, ch snoozeChoice) {
	if r.Item == nil {
		return
	}
	if !a.may(r.Machine, "write") {
		return
	}
	id := r.Item.ID
	a.sheet, a.snoozePick = nil, ""
	go func() {
		p := ch.params(a.now())
		p["id"], p["action"] = id, "snooze"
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
	if r.Item == nil {
		return
	}
	if !a.may(r.Machine, "write") {
		return
	}
	id := r.Item.ID
	a.sheet = nil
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
	if r.Item == nil {
		return
	}
	if !a.may(r.Machine, "write") {
		return
	}
	it := *r.Item
	a.sheet = nil
	key, at := "", int64(0)
	if ag := r.Agent; ag != nil && it.Window != "" {
		key, at = stateKey(r.Machine, ag.Session, ag.Window), ag.StateAt
	}
	go func() {
		if err := a.B.Dismiss(r.Machine, it.ID); err != nil {
			a.fail(r.Machine, "Not dismissed", err)
			return
		}
		a.pending <- func() {
			if key != "" {
				if a.dismissed == nil {
					a.dismissed = map[string]int64{}
				}
				a.dismissed[key] = at
			}
		}
		if it.Kind == dc.AttentionAsk || it.Kind == dc.AttentionOutbox {
			a.Toast("Dismissed " + r.Name() + ".")
		} else {
			a.offer("Dismissed "+r.Name()+".", func() error {
				_, err := a.B.Mark(r.Machine, map[string]any{"id": it.ID, "action": "restore"})
				if err == nil && key != "" {
					a.pending <- func() { delete(a.dismissed, key) }
				}
				return err
			})
		}
		a.B.Refresh()
	}()
}

func canDismiss(it *dc.AttentionItem) bool {
	return it != nil && (!heldItem(it) || isAsk(it)) && it.Kind != dc.AttentionOutbox
}

func stateKey(machine, session, window string) string {
	return machine + "\x00" + session + "\x00" + window
}

func (a *App) hidden(r Row) bool {
	if r.Item != nil || r.Agent == nil || len(a.dismissed) == 0 {
		return false
	}
	at, ok := a.dismissed[stateKey(r.Machine, r.Agent.Session, r.Agent.Window)]
	return ok && at == r.Agent.StateAt
}

func (a *App) inboxNow(filter string) Inbox {
	return BuildInbox(a.snap.Machines, filter).Without(a.hidden)
}

func (a *App) sheetActions(c *ui.Context, s *Style, r Row) {
	it := r.Item
	snooze := appui.Snoozable(it) && !heldItem(it)
	wake := it != nil && it.SnoozedUntil != 0
	dismiss := canDismiss(it)
	if !snooze && !wake && !dismiss {
		return
	}
	picking := snooze && a.snoozePick == r.Key()
	if picking {
		a.overBack("snooze", func() { a.snoozePick = "" })
	}
	ui.Column(c.Key("actions")).Gap(10).Children(func() {
		ui.Row(c).Gap(10).Wrap().Children(func() {
			if snooze && s.Pill(c.Key("snooze"), "Snooze", btnSecondary, 48).Grow(1).Basis(0).Clicked() {
				if picking {
					a.snoozePick = ""
				} else {
					a.snoozePick = r.Key()
				}
			}
			if wake && s.Pill(c.Key("wake"), "Wake", btnSecondary, 48).Grow(1).Basis(0).Clicked() {
				a.wake(r)
			}
			if dismiss && s.Pill(c.Key("dismiss"), "Dismiss", btnSecondary, 48).Grow(1).Basis(0).Clicked() {
				a.dismiss(r)
			}
		})
		if !picking {
			return
		}
		s.Txt(c, "Snooze for how long?", s.Type.Meta, s.Text2)
		ui.Row(c.Key("lengths")).Gap(8).Wrap().Children(func() {
			for _, ch := range snoozeChoices {
				if ch.params(a.now())["until_change"] != nil && it.Window == "" {
					continue
				}
				if s.Pill(c.Key(ch.label), ch.label, btnSecondary, 48).Clicked() {
					a.snooze(r, ch)
				}
			}
		})
	})
}

func snoozedWords(now time.Time, until int64) string {
	if until < 0 {
		return "Snoozed until it changes"
	}
	t := time.Unix(0, until).In(now.Location())
	y, m, d := now.Date()
	ty, tm, td := t.Date()
	if y == ty && m == tm && d == td {
		return "Snoozed until " + t.Format("15:04")
	}
	return "Snoozed until " + t.Format("Mon 15:04")
}

func (a *App) undoView(c *ui.Context, s *Style) bool {
	u := a.undo
	if u == nil {
		return false
	}
	if a.now().Sub(u.at) > undoWindow {
		a.undo = nil
		return false
	}
	c.After(undoWindow - a.now().Sub(u.at))
	ui.Overlay(c, func() {
		w, h := c.Size()
		ui.Box(c.Key("undo")).Absolute().Left(20).Top(h - 148).Width(w - 40).Center().Children(func() {
			ui.Row(c).Padding(4, 4, 4, 20).Gap(12).Radius(28).Background(s.PrimBg).AlignItems(ui.Center).MaxWidth(min(w-40, 520)).Children(func() {
				s.Txt(c, u.text, s.Type.RowLine, s.PrimFg).Wrap().Grow(1).Basis(0)
				b := ui.ButtonBase(c.Key("undo-btn")).Height(48).PaddingX(18).Radius(24).Background(ui.Color{R: s.PrimFg.R, G: s.PrimFg.G, B: s.PrimFg.B, A: 30}).Center().Label("Undo").Children(func() {
					s.Txt(c, "Undo", appui.Font{Size: 15, Line: 20, Weight: 500}, s.PrimFg)
				})
				s.press(b)
				if b.Clicked() {
					a.runUndo()
				}
			})
		})
	})
	return true
}
