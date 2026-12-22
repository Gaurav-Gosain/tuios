package phone

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type queueState struct {
	list   []Queued
	loaded bool
	at     time.Time
}

func (a *App) loadQueue(r Route, qs *queueState) {
	if qs.loaded && a.now().Sub(qs.at) < 3*time.Second {
		return
	}
	qs.loaded, qs.at = true, a.now()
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

func (a *App) queue(r Route, ag dc.Agent, text string, qs *queueState) {
	go func() {
		id, err := a.B.Queue(r.Machine, ag, text)
		if err != nil {
			a.Toast("Not sent: " + err.Error())
			a.pending <- func() { a.returnDraft(r, text) }
			return
		}
		a.pending <- func() {
			qs.loaded = false
			if id != "" {
				a.queuedText[id] = text
			}
		}
		if id == "" {
			a.Toast("Sent to " + r.Title)
		} else {
			a.Toast("Queued for " + r.Title)
		}
	}()
}

func (a *App) unqueue(r Route, q Queued, now bool, qs *queueState) {
	text := a.queuedText[q.ID]
	go func() {
		err := a.B.Unqueue(r.Machine, r.Session, r.Window, q.ID, text, now)
		a.pending <- func() {
			qs.loaded = false
			if err == nil {
				delete(a.queuedText, q.ID)
			}
		}
		switch {
		case err != nil:
			a.Toast("The queue did not change: " + err.Error())
		case now:
			a.Toast("Sent to " + r.Title)
		default:
			a.Toast("The message is not sent.")
		}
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
				if q.State == "delivering" {
					return
				}
				ui.Row(c).Margin(8, 0, 0, 0).Gap(8).Justify(ui.End).Children(func() {
					if s.Pill(c.Key("cancel"), "Cancel", btnGhost, 36).Label("Cancel: " + q.Preview).Clicked() {
						a.unqueue(r, q, false, qs)
					}
					if _, ok := a.queuedText[q.ID]; ok && !waits {
						if s.Pill(c.Key("now"), "Send now", btnSecondary, 36).Label("Send now: " + q.Preview).Clicked() {
							a.unqueue(r, q, true, qs)
						}
					}
				})
			})
		}
	})
}
