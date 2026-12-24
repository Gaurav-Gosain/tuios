//go:build mygo0

package phone

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type queueState struct {
	list   []Queued
	loaded bool
	at     time.Time
	busy   string
	gen    int
}

func (a *App) loadQueue(r Route, qs *queueState) {
	if qs.loaded && qs.gen == a.queueGen && a.now().Sub(qs.at) < 3*time.Second {
		return
	}
	qs.loaded, qs.at, qs.gen = true, a.now(), a.queueGen
	go func() {
		list, err := a.B.Queued(r.Machine, r.Session, r.Window)
		a.pending <- func() {
			if err == nil {
				qs.list = list
			}
		}
		a.redraw()
	}()
}

func (a *App) unqueue(r Route, q Queued, now bool, qs *queueState) {
	text, draft := a.queuedText[q.ID], "thread-"+r.key()
	if qs.busy != "" {
		return
	}
	qs.busy = q.ID
	if now {
		a.flying[draft], a.draftsDue = text, true
	}
	go func() {
		err := a.B.Unqueue(r.Machine, r.Session, r.Window, q.ID)
		canceled := err == nil
		if canceled && now {
			err = a.B.SendNow(r.Machine, r.Session, r.Window, text)
		}
		a.pending <- func() {
			qs.busy, qs.loaded = "", false
			if now {
				delete(a.flying, draft)
			}
			if canceled {
				delete(a.queuedText, q.ID)
			}
			words := "The message is not sent."
			switch {
			case err != nil && canceled:
				a.returnDraft(r, text)
				words = "Not sent: " + refusedWords(r.Machine, "write", err) + " Your text is in the message box."
				if dc.VerbReplyLost(err) {
					words = r.Machine + " did not confirm the message. Look at the pane before you send it again."
				}
			case err != nil:
				words = "The queue did not change: " + refusedWords(r.Machine, "write", err)
			case now:
				words = "Sent to " + r.Title
			}
			a.toast, a.toastAt = words, a.now()
		}
		a.redraw()
	}()
}

func queuedWhy(state string) string {
	switch state {
	case "delivering":
		return "Typing now"
	case "stalled":
		return "The agent did not take it"
	}
	return "Waits until the agent stops work"
}

func (a *App) queuedRows(c *ui.Context, s *Style, r Route, qs *queueState, waits bool) {
	if len(qs.list) == 0 {
		return
	}
	ui.Column(c.Key("queued")).Margin(8, 12, 0, 12).Gap(8).Shrink(0).Children(func() {
		s.Txt(c, plural(len(qs.list), "message waits", "messages wait"), s.Type.Meta, s.Text3).PaddingX(8)
		for _, q := range qs.list {
			ui.Column(c.Key("q-"+q.ID)).Padding(12, 12, 12, 16).Gap(2).Radius(appui.PhoneSelRadius).Background(s.Well).Children(func() {
				s.Txt(c, strings.TrimSpace(q.Preview), s.Type.RowLine, s.Text).SingleLine().Ellipsis("...")
				why := queuedWhy(q.State)
				if waits {
					why = "Waits until you answer the agent"
				}
				s.Txt(c, why, s.Type.Meta, s.Text3).SingleLine().Ellipsis("...")
				if q.State == "delivering" || qs.busy == q.ID {
					return
				}
				ui.Row(c).Margin(8, 0, 0, 0).Gap(8).Justify(ui.End).Children(func() {
					if s.Pill(c.Key("cancel"), "Cancel", btnGhost, 48).Label("Cancel: " + q.Preview).Clicked() {
						a.unqueue(r, q, false, qs)
					}
					if _, ok := a.queuedText[q.ID]; ok && !waits {
						if s.Pill(c.Key("now"), "Send now", btnSecondary, 48).Label("Send now: " + q.Preview).Clicked() {
							a.unqueue(r, q, true, qs)
						}
					}
				})
			})
		}
	})
}
