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
		d := a.draft("thread-" + r.key())
		ui.Row(c).Margin(8, 12, 12, 12).Height(52).Radius(26).Background(s.Well).Padding(0, 6, 0, 20).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
			in := ui.TextInput(c.Key("msg"), d).Placeholder("Message "+r.Title).PlaceholderColor(s.Text3).Padding(0).Font(UIFont).FontSize(16).
				TextColor(s.Text).Background(ui.Color{}).Border(0, ui.Color{}).ReturnKey(ui.ReturnSend).Grow(1).Basis(0)
			send := ui.ButtonBase(c.Key("send")).Size(40, 40).Radius(20).Background(s.Fill2).Center().Label("Send").Children(func() {
				Icon(c, "arrow-up", 20, s.Text2)
			}).Clicked()
			if (in.Submitted() || send) && strings.TrimSpace(*d) != "" {
				text := *d
				*d = ""
				target := dc.Agent{Session: r.Session, Window: r.Window, Name: r.Title}
				if ag != nil {
					target = *ag
				}
				if agent {
					a.queue(r, target, strings.TrimSpace(text), qs)
				} else {
					a.reply(Row{Machine: r.Machine, Agent: &target}, text)
				}
				ts.loaded = false
			}
		})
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
