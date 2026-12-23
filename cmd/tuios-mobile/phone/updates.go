package phone

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type workerUpdate struct {
	pane        paneID
	label, text string
	at          int64 // milliseconds, like transcript entries
}

type workerMail struct {
	busy, loaded bool
	mark         uint64
	retry        time.Time
	messages     []dc.Message
	byReply      map[string][]workerUpdate
}

func (a *App) followMail(c *ui.Context, t *talk, m *Machine, l AgentList) {
	mail := &t.mail
	if l.Count() == 0 || t.why != nil {
		mail.messages, mail.byReply, mail.loaded = nil, nil, false
		return
	}
	if !mail.busy && m != nil && m.Up() && (!mail.loaded || mail.mark != t.mark) {
		if wait := mail.retry.Sub(a.now()); wait > 0 {
			c.After(wait)
		} else {
			mail.busy = true
			r, mark := t.r, t.mark
			go func() {
				// Thread peeks at the session without consuming the lead's mail.
				msgs, err := a.B.Thread(r.Machine, r.Session)
				a.pending <- func() {
					mail.busy = false
					if err != nil {
						mail.retry = a.now().Add(talkRetry)
						return
					}
					mail.messages, mail.mark, mail.loaded, mail.byReply = msgs, mark, true, nil
				}
				a.redraw()
			}()
		}
	}
	if mail.byReply == nil && len(mail.messages) > 0 && t.conv.Loaded() {
		mail.byReply = updatesByReply(t.r, l, mail.messages, t.conv.Blocks())
	}
}

// The two verbs share no reply ID. Place direct exchanges between a
// prompt (or the previous reply) and the next dated reply. Rendering an
// older page must never pull all earlier mail into its first answer.
func updatesByReply(r Route, l AgentList, msgs []dc.Message, blocks []appui.Block) map[string][]workerUpdate {
	workers := map[paneID]Row{}
	for _, rows := range l {
		for _, w := range rows {
			workers[talkRoute(w).paneID()] = w
		}
	}
	var updates []workerUpdate
	for _, msg := range msgs {
		if msg.Held || msg.SentAt <= 0 || msg.Session != "" && msg.Session != r.Session {
			continue
		}
		peer := r.paneID()
		at := msg.SentAt
		outgoing := msg.From == r.Window && msg.OriginPane == ""
		switch {
		case outgoing:
			peer.window = msg.To
		case msg.To == r.Window && !msg.Unread:
			peer.window = msg.From
			if msg.OriginPane != "" {
				peer = paneID{strings.ToLower(msg.OriginLink), msg.OriginPane}
			}
			at = max(at, msg.ReadAt)
		default:
			continue
		}
		worker, ok := workers[peer]
		if !ok {
			continue
		}
		label := worker.Name() + " · " + worker.Machine
		if outgoing {
			label = "To " + label
		}
		body := msg.Text
		if msg.Subject != "" {
			body = strings.TrimSpace(msg.Subject + "\n" + body)
		}
		updates = append(updates, workerUpdate{peer, label, body, time.Unix(0, at).UnixMilli()})
	}
	slices.SortStableFunc(updates, func(a, b workerUpdate) int { return cmp.Compare(a.at, b.at) })
	out := map[string][]workerUpdate{}
	var start int64
	for i := range blocks {
		b := &blocks[i]
		if b.Kind != appui.BlockPrompt && b.Kind != appui.BlockProse {
			continue
		}
		end := b.Entry.At
		if b.Kind == appui.BlockProse && start > 0 && end >= start {
			for len(updates) > 0 && updates[0].at <= end {
				if updates[0].at >= start {
					out[b.Key] = append(out[b.Key], updates[0])
				}
				updates = updates[1:]
			}
		}
		start = end
	}
	return out
}

func (a *App) updateFold(c *ui.Context, s *Style, t *talk, key string, updates []workerUpdate) {
	agents := map[paneID]bool{}
	for _, u := range updates {
		agents[u.pane] = true
	}
	label := count(len(updates), "update") + " from " + count(len(agents), "agent")
	open := t.open[key]
	head := ui.ButtonBase(c.Key(key)).Row().MinHeight(44).Gap(6).Justify(ui.Start).AlignItems(ui.Center).Label(label).Children(func() {
		Icon(c, chevron(open), 16, s.Text3).Shrink(0)
		s.Txt(c, label, fontSubhead, s.Text2).Wrap()
	})
	if head.Clicked() {
		a.unfold(t, key)
	}
	if open {
		ui.Column(c).Padding(12, 16).Gap(12).MarginBottom(12).Radius(14).Background(s.Well).Children(func() {
			for i, u := range updates {
				if i > 0 {
					s.Hairline(c, 0)
				}
				ui.Column(c).Gap(4).Children(func() {
					s.Txt(c, u.label, s.Type.Section, s.Text2).Wrap()
					s.Txt(c, u.text, s.Type.RowLine, s.Text).Wrap().Selectable()
				})
			}
		})
	}
}
