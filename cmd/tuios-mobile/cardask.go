package main

import (
	"log"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const replyFor = 8 * time.Second

// cardReply is what came of an answer from the live card.
type cardReply struct {
	ask, words string
	kind       string
	// until is when the card stops showing it, or zero while the answer is on
	// its way.
	until time.Time
}

// askOf is the question of an agent for the live card, with the buttons that
// the notification of the same question has.
func (n *notifier) askOf(r phone.Row) *livecard.Ask {
	n.mu.Lock()
	defer n.mu.Unlock()
	key := phone.AgentKey{Machine: r.Machine, Session: r.Session(), Window: r.Window()}
	reply, answered := n.replies[key]
	if answered && !reply.until.IsZero() && time.Now().After(reply.until) {
		delete(n.replies, key)
		answered = false
	}
	var ask *livecard.Ask
	if phone.Alerts(r.Item) {
		a := n.kept.Alerts[noteID(r.Machine, r.Item.ID)]
		if a != nil && !sameRequest(a.Item, *r.Item, a.Cut) {
			a = nil
		}
		if a != nil {
			ask = phone.AskOf(r, a.Prompt, a.Cut, n.lock(), n.rights(r.Machine))
		} else {
			ask = phone.AskOf(r, nil, false, n.lock(), phone.Rights{})
		}
		if a == nil || a.Answered || !n.tracks() {
			ask.May = nil
		} else {
			ask.Item = askItem(r.Machine, r.Item)
		}
		n.asked[ask.ID] = key
	}
	switch {
	case !answered:
	case ask == nil:
		ask = &livecard.Ask{ID: reply.ask, Kind: reply.kind, Note: reply.words}
	case ask.ID == reply.ask:
		ask.Note, ask.May = reply.words, nil
	}
	return ask
}

// askItem names a question on this device, for the calls of the live card.
func askItem(machine string, it *dc.AttentionItem) string {
	return noteID(machine, it.ID) + " " + it.RequestID
}

func (n *notifier) rights(machine string) phone.Rights {
	for _, m := range n.b.Snapshot().Machines {
		if m.Name == machine {
			return m.Rights
		}
	}
	return phone.Rights{}
}

// cardAnswer sends the answer of a button on the live card. id is the question
// that the card showed: another question of the same agent gets no answer.
func (n *notifier) cardAnswer(id, action string) {
	handled := func() {
		if n.handled != nil {
			n.handled(id)
		}
	}
	n.mu.Lock()
	var a *alert
	note := ""
	for k, x := range n.kept.Alerts {
		if x.Count == 0 && phone.AskID(x.row(), x.Prompt) == id {
			a, note = x, k
		}
	}
	key, known := n.asked[id]
	switch {
	case a == nil:
		n.mu.Unlock()
		defer handled()
		log.Printf("live card: %s for a question that is closed", action)
		if known {
			n.reply(key, cardReply{ask: id, words: "The question is closed. Nothing was sent."}, true)
		}
		return
	case a.Answered:
		n.mu.Unlock()
		log.Printf("live card: %s for a question that is answered", action)
		return
	}
	r := a.row()
	key = phone.AgentKey{Machine: r.Machine, Session: r.Session(), Window: r.Window()}
	may := phone.AskOf(r, a.Prompt, a.Cut, n.lock(), n.rights(r.Machine)).May
	if !n.tracks() || !slices.Contains(may, action) {
		n.mu.Unlock()
		defer handled()
		log.Printf("live card: %s is not allowed on the card", action)
		n.reply(key, cardReply{ask: id, kind: r.Item.Kind, words: "Open tuios to answer."}, true)
		return
	}
	shown := a.Shown
	a.Answered = true
	n.saveLocked()
	n.mu.Unlock()
	release := func() {}
	if n.awake != nil {
		release = n.awake()
	}
	go func() {
		defer release()
		defer handled()
		n.reply(key, cardReply{ask: id, kind: r.Item.Kind, words: "Sending"}, false)
		if shown {
			n.say(note, r.Name(), "Sending your answer", "")
		}
		_, err := n.send(a, action, "")
		words := map[string]string{livecard.Allow: "Allowed", livecard.Deny: "Rejected"}[action]
		if err != nil {
			words = phone.AnswerWords(r.Machine, err)
			log.Printf("live card: %s: %v", action, err)
		} else {
			log.Printf("live card: %s sent", action)
		}
		n.reply(key, cardReply{ask: id, kind: r.Item.Kind, words: words}, true)
		if err != nil {
			if shown {
				n.say(note, r.Name(), words, "")
			}
			return
		}
		if n.answered != nil {
			n.answered(r)
		}
		n.mu.Lock()
		a.Shown = false
		n.hideLocked(note)
		n.saveLocked()
		n.mu.Unlock()
		n.flush()
	}()
}

func (n *notifier) reply(key phone.AgentKey, r cardReply, over bool) {
	if over {
		r.until = time.Now().Add(replyFor)
	}
	n.mu.Lock()
	n.replies[key] = r
	n.mu.Unlock()
	if n.moved == nil {
		return
	}
	go n.moved()
	if over {
		time.AfterFunc(replyFor+100*time.Millisecond, n.moved)
	}
}
