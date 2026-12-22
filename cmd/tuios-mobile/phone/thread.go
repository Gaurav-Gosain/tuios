package phone

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type threadState struct {
	msgs   []dc.Message
	err    string
	loaded bool
	at     time.Time
}

func (a *App) threadScreen(c *ui.Context, s *Style, r Route, alone bool) {
	a.header(c, s, r.Title, "Messages · "+meta(r.Session, r.Machine), alone, nil)
	body := ui.Column(c.Key("thread-" + r.key())).Grow(1).Basis(0)
	ts := ui.Local(body, "thread", func() threadState { return threadState{} })
	if !ts.loaded || a.now().Sub(ts.at) > 5*time.Second {
		ts.loaded, ts.at = true, a.now()
		go func() {
			msgs, err := a.B.Thread(r.Machine, r.Session)
			a.pending <- func() {
				ts.msgs = filterThread(msgs, r.Window)
				ts.err = ""
				if err != nil {
					ts.err = err.Error()
				}
			}
			a.redraw()
		}()
	}
	body.Children(func() {
		ui.Scroll(c.Key("msgs")).Grow(1).Basis(0).Children(func() {
			ui.Column(c).Padding(8, appui.PhoneMargin, 16, appui.PhoneMargin).Gap(14).Children(func() {
				if ts.err != "" {
					s.Txt(c, ts.err, s.Type.Meta, s.Need).Wrap()
				}
				if len(ts.msgs) == 0 && ts.err == "" {
					s.Txt(c, "No messages yet.", s.Type.RowLine, s.Text2)
				}
				for _, m := range ts.msgs {
					a.message(c, s, m, r.Window)
				}
			})
		})
		ag, it := a.agentOf(r.Machine, r.Session, r.Window)
		agent := ag != nil && ag.Harness != ""
		qs := ui.Local(body, "queue", func() queueState { return queueState{} })
		if agent {
			a.loadQueue(r, qs)
			a.queuedRows(c, s, r, qs, it != nil && appui.Answerable(it))
		}
		a.composer(c, s, r, ag, qs, "Message "+r.Title, func() { ts.loaded = false })
	})
}

func (a *App) returnDraft(r Route, text string) {
	if d := a.draft("thread-" + r.key()); strings.TrimSpace(*d) == "" {
		*d = text
	}
}

func (a *App) composer(c *ui.Context, s *Style, r Route, ag *dc.Agent, qs *queueState, hint string, sent func()) {
	d := a.draft("thread-" + r.key())
	submit := func(text string) {
		target := dc.Agent{Session: r.Session, Window: r.Window, Name: r.Title}
		if ag != nil {
			target = *ag
		}
		if target.Harness != "" {
			a.queue(r, target, strings.TrimSpace(text), qs)
		} else {
			a.reply(Row{Machine: r.Machine, Agent: &target}, text)
		}
		sent()
	}
	m := a.machineOf(r.Machine)
	up := m == nil || m.Up()
	ready := up && strings.TrimSpace(*d) != ""
	ui.Row(c.Key("composer")).Margin(8, 12, 12, 12).MinHeight(52).Radius(26).Background(s.Well).Padding(6, 6, 6, 20).AlignItems(ui.End).Gap(8).Shrink(0).Children(func() {
		ui.TextAreaBase(c.Key("msg"), d).Placeholder(hint).PlaceholderColor(s.Text3).Padding(9, 0).Font(UIFont).FontSize(16).FixedLineHeight(22).
			TextColor(s.Text).Lines(1, 6).Autocorrect(true).ReturnKey(ui.ReturnSend).Grow(1).Basis(0).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || k.Mods != 0 {
					return false
				}
				if text := k.Text(); up && strings.TrimSpace(text) != "" {
					k.SetText("")
					submit(text)
				}
				return true
			})
		bg, fg := s.Fill2, s.Text3
		if ready {
			bg, fg = s.PrimBg, s.PrimFg
		}
		send := ui.ButtonBase(c.Key("send")).Size(40, 40).Radius(20).Background(bg).Center().Label("Send").Children(func() {
			Icon(c, "arrow-up", 20, fg)
		})
		if send.Clicked() && ready {
			text := *d
			*d = ""
			submit(text)
		}
	})
}

func filterThread(msgs []dc.Message, window string) []dc.Message {
	if window == "" {
		return msgs
	}
	var out []dc.Message
	for _, m := range msgs {
		if m.From == window || m.To == window || m.To == "" {
			out = append(out, m)
		}
	}
	return out
}

func (a *App) message(c *ui.Context, s *Style, m dc.Message, window string) {
	mine := m.From != window
	from := m.FromName
	if from == "" {
		from = m.From
	}
	if mine && (from == "" || strings.Contains(from, "unnamed")) {
		from = "You"
	}
	ui.Column(c).Gap(4).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			s.Txt(c, from, s.Type.RowName, s.Text).SingleLine().Ellipsis("...").Grow(1).Basis(0)
			s.Txt(c, Age(a.now(), m.SentAt, false), s.Type.Meta, s.Text3).FontFeatures("tnum")
		})
		text := m.Text
		if m.Subject != "" && !strings.HasPrefix(text, m.Subject) {
			text = m.Subject + "\n" + text
		}
		s.Txt(c, text, s.Type.RowLine, s.Text2).Wrap().Selectable()
		ui.Box(c).Height(6)
		s.Hairline(c, 0)
	})
}
