package main

import (
	"log"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type notifier struct {
	b  *backend
	on func() bool

	syncMu sync.Mutex
	mu     sync.Mutex
	front  bool
	shown  map[string]*mygo.Notification
	items  map[string]phone.Row
	choice map[string][]string
}

func newNotifier(b *backend, on func() bool) *notifier {
	n := &notifier{b: b, on: on, front: true, shown: map[string]*mygo.Notification{}, items: map[string]phone.Row{}, choice: map[string][]string{}}
	mygo.App.OnNotificationAction(n.action)
	mygo.App.OnDidBecomeActive(func() { n.setFront(true) })
	mygo.App.OnDidResignActive(func() { n.setFront(false) })
	return n
}

func (n *notifier) setFront(front bool) {
	n.mu.Lock()
	n.front = front
	n.mu.Unlock()
	go n.sync()
}

func noteID(machine, item string) string { return "tuios:" + machine + ":" + item }

func (n *notifier) sync() {
	n.syncMu.Lock()
	defer n.syncMu.Unlock()
	snap := n.b.Snapshot()
	want := map[string]phone.Row{}
	n.mu.Lock()
	show := !n.front && n.on()
	n.mu.Unlock()
	if show {
		for _, m := range snap.Machines {
			for i := range m.State.Items {
				it := m.State.Items[i]
				if !appui.NeedsItem(&it) || !appui.Answerable(&it) {
					continue
				}
				var ag *dc.Agent
				for j := range m.State.Agents {
					if a := m.State.Agents[j]; a.Session == it.Session && a.Window == it.Window {
						ag = &a
					}
				}
				want[noteID(m.Name, it.ID)] = phone.Row{Machine: m.Name, Agent: ag, Item: &it, Since: it.Since}
			}
		}
	}
	var gone []*mygo.Notification
	var add []mygo.NotificationOptions
	n.mu.Lock()
	for id, note := range n.shown {
		if _, ok := want[id]; !ok {
			gone = append(gone, note)
			delete(n.shown, id)
			delete(n.items, id)
		}
	}
	for id, r := range want {
		n.items[id] = r
		if n.shown[id] == nil {
			add = append(add, n.options(id, r))
		}
	}
	n.mu.Unlock()
	for _, note := range gone {
		note.Close()
	}
	for _, o := range add {
		note := mygo.NewNotification(o)
		if err := note.Show(); err != nil {
			log.Printf("notify: %v", err)
			continue
		}
		n.mu.Lock()
		n.shown[o.ID] = note
		n.mu.Unlock()
	}
}

func (n *notifier) options(id string, r phone.Row) mygo.NotificationOptions {
	it := r.Item
	o := mygo.NotificationOptions{ID: id, Subtitle: r.Session() + " on " + r.Machine, Level: mygo.NotificationTimeSensitive}
	reply := mygo.NotificationAction{ID: "reply", Title: "Reply", Input: &mygo.NotificationInput{Placeholder: "Tell " + r.Name() + " what to do", Button: "Send"}}
	if it.Kind == dc.AttentionApproval {
		title, cmd := phone.Decision(it)
		o.Title = r.Name() + ": " + title
		o.Body = cmd
		o.Actions = []mygo.NotificationAction{
			{ID: "allow", Title: "Allow", Authenticate: true},
			{ID: "deny", Title: "Deny", Destructive: true, Authenticate: true},
			reply,
		}
		return o
	}
	o.Title = r.Name() + " asks"
	o.Body = it.Summary
	var choices []string
	for i, c := range it.Options {
		if i == 2 {
			break
		}
		choices = append(choices, c)
		o.Actions = append(o.Actions, mygo.NotificationAction{ID: "choice-" + itoa(i), Title: c, Authenticate: true})
	}
	n.choice[id] = choices
	o.Actions = append(o.Actions, reply)
	return o
}

func itoa(i int) string {
	return string(rune('0' + i))
}

func (n *notifier) action(id, action, text string) {
	n.mu.Lock()
	r, ok := n.items[id]
	choices := n.choice[id]
	n.mu.Unlock()
	if !ok || r.Item == nil {
		log.Printf("notify: %s for an item no longer shown", action)
		return
	}
	it := *r.Item
	go func() {
		var err error
		for try := 0; try < 20; try++ {
			if err = n.run(r, it, choices, action, text); err == nil {
				break
			}
			time.Sleep(time.Second)
		}
		if err != nil {

			log.Printf("notify: %s on %s: %v", action, id, err)
			note := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: r.Name(), Body: "Not sent: " + err.Error(), Level: mygo.NotificationPassive})
			_ = note.Show()
			return
		}
		log.Printf("notify: %s on %s sent", action, id)
		n.mu.Lock()
		note := n.shown[id]
		delete(n.shown, id)
		n.mu.Unlock()
		if note != nil {
			note.Close()
		}
	}()
}

func (n *notifier) run(r phone.Row, it dc.AttentionItem, choices []string, action, text string) error {
	switch {
	case action == "allow":
		return n.b.Approve(r.Machine, it, false)
	case action == "deny":
		return n.b.Deny(r.Machine, it, "")
	case action == "reply" && strings.TrimSpace(text) != "":
		if it.Kind == dc.AttentionApproval {
			return n.b.Deny(r.Machine, it, text)
		}
		return n.reply(r, text)
	case strings.HasPrefix(action, "choice-"):
		i := int(action[len("choice-")] - '0')
		if i >= 0 && i < len(choices) {
			return n.reply(r, choices[i])
		}
	}
	return nil
}

func (n *notifier) reply(r phone.Row, text string) error {
	ag := dc.Agent{Session: r.Item.Session, Window: r.Item.Window}
	if r.Agent != nil {
		ag = *r.Agent
	}
	return n.b.Reply(r.Machine, ag, text)
}
