package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

func toasts(c *ui.Context) { toastsAt(c, nil) }

const toastsShown = 2

const (
	toastLife       = 4 * time.Second
	toastActionLife = 8 * time.Second
	toastHoldMax    = 3 * toastLife
)

type toastShown struct{ at time.Time }

func showToast(c *ui.Context, msg string) {
	c.AddToast(ui.Toast{ID: msg, Title: msg, Data: &toastShown{at: c.Now()}})
}

func toastDue(at, now time.Time, action, hovered bool) (bool, time.Duration) {
	life := toastLife
	if action {
		life = toastActionLife
	}
	if hovered {
		life = max(life, toastHoldMax)
	}
	left := life - now.Sub(at)
	return left <= 0, left
}

func toastsAt(c *ui.Context, in *ui.Rect) {
	pal := paletteFor(c)
	fill := pal.popover
	if pal.dark {
		fill = pal.popover.Mix(pal.text, 0.06)
	}
	w, h := c.Size()
	if in != nil && in.W < 220 {
		in = nil
	}
	maxW := min(dialogW, w-2*sp4)
	if in != nil {
		maxW = min(maxW, in.W-2*sp3)
	}
	move := ui.ElementTransition{
		Animation: &motionBase,
		Position:  true,
		Enter:     &ui.Motion{Y: 14, Opacity: 0, Scale: 0.98},
		Exit:      &ui.Motion{Y: 8, Opacity: 0, Scale: 0.98},
	}
	ui.ToastViewportBase(c, func(viewport ui.Element, list []ui.Toast) {
		if in != nil {
			viewport.Left(in.X).Right(w - in.X - in.W).Bottom(h - in.Y - in.H + sp3).AlignItems(ui.Center).Gap(sp2)
		} else {
			viewport.Bottom(48).AlignItems(ui.Center).Gap(sp2)
		}
		now := c.Now()
		var next time.Duration
		var over []string
		for i, t := range list {
			if i < len(list)-toastsShown {
				over = append(over, t.ID)
			}
		}
		for _, t := range list[max(0, len(list)-toastsShown):] {
			p := ui.ToastBase(c, t)
			if ts, ok := t.Data.(*toastShown); ok {
				due, left := toastDue(ts.at, now, t.Action != "", p.Root.Hovered())
				if due {
					over = append(over, t.ID)
				} else if next == 0 || left < next {
					next = left
				}
			}
			box := p.Root.Row().AlignItems(ui.Center).Gap(sp3).Padding(10, sp4).Radius(rCard).
				MaxWidth(maxW).Background(fill).TextColor(pal.text).Border(1, pal.kbdBorder).
				Shadow(0, 2, 4, 0, ui.RGBA(0, 0, 0, 0.12)).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.22))
			box.Transition(move)
			box.Children(func() {
				ui.Column(c).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					title := ui.Text(c, t.Title).FontSize(fsBody).LineHeight(1.4).MaxLines(3)
					if t.Description != "" {
						title.FontWeight(wMedium)
						ui.Text(c, t.Description).FontSize(fsSmall).TextColor(pal.textMuted).LineHeight(1.4).MaxLines(3)
					}
				})
				if t.Action == "" {
					return
				}
				b := p.ActionButton().Height(hControlSm).Padding(0, 10).Radius(rControl).Shrink(0).TextColor(pal.accent).FontSize(fsBody).FontWeight(wMedium)
				if b.Hovered() {
					b.Background(pal.rowHover)
				}
				b.Children(func() { ui.Text(c, t.Action).SingleLine() })
			})
		}
		for _, id := range over {
			c.CloseToast(id)
		}
		if next > 0 {
			c.After(next)
		}
	})
}

func (a *App) ckPromptToast(msg string) {
	a.toast(msg)
	if a.ck.promptToasts == nil {
		a.ck.promptToasts = map[string]string{}
	}
	a.ck.promptToasts[msg] = a.ck.shown.key
}

func (a *App) dropStalePromptToasts(c *ui.Context) {
	for msg, key := range a.ck.promptToasts {
		if key != a.ck.cardKey {
			c.CloseToast(msg)
			delete(a.ck.promptToasts, msg)
		}
	}
}
