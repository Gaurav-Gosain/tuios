package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type notifier struct {
	b   *backend
	on  func() bool
	dir string

	syncMu sync.Mutex
	mu     sync.Mutex
	front  bool
	seen   bool
	shown  map[string]*mygo.Notification
	items  map[string]phone.Row
	choice map[string][]string
	pushed map[string]bool
	keep   func(r phone.Row, text, why string) error
}

func newNotifier(b *backend, dir string, on func() bool, keep func(r phone.Row, text, why string) error) *notifier {
	n := &notifier{b: b, keep: keep, on: on, dir: dir, front: true, shown: map[string]*mygo.Notification{}, items: map[string]phone.Row{}, choice: map[string][]string{}, pushed: map[string]bool{}}
	mygo.App.OnNotificationAction(n.action)
	mygo.App.OnDidBecomeActive(func() { n.setFront(true) })
	mygo.App.OnDidResignActive(func() { n.setFront(false) })
	return n
}

func (n *notifier) setFront(front bool) {
	n.mu.Lock()
	n.front, n.seen = front, true
	n.mu.Unlock()
	go n.sync()
}

func (n *notifier) inFront() bool { return n.front && n.seen }

func noteID(machine, item string) string { return "tuios:" + machine + ":" + item }

func (n *notifier) sync() {
	n.syncMu.Lock()
	defer n.syncMu.Unlock()
	snap := n.b.Snapshot()
	want := map[string]phone.Row{}
	n.mu.Lock()
	show := !n.inFront() && n.on()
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
	up := map[string]bool{}
	for _, m := range snap.Machines {
		up[m.Name] = m.State.Up
	}
	var gone []*mygo.Notification
	var add []mygo.NotificationOptions
	n.mu.Lock()
	for id, note := range n.shown {
		if n.pushed[id] && !up[n.items[id].Machine] && show {
			continue
		}
		if _, ok := want[id]; !ok {
			if n.pushed[id] {
				n.forgetLocked(id)
			}
			delete(n.pushed, id)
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
		if len(it.Risk) > 0 {
			o.Actions = []mygo.NotificationAction{{ID: "deny", Title: "Reject", Destructive: true, Authenticate: true}}
			return o
		}
		o.Actions = []mygo.NotificationAction{
			{ID: "allow", Title: "Allow once", Authenticate: true},
			{ID: "deny", Title: "Reject", Destructive: true, Authenticate: true},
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

func (n *notifier) fromPush(machine string, p pushPayload) {
	if p.ContentFree {
		id := "tuios:" + machine + ":waiting"
		n.mu.Lock()
		old := n.shown[id]
		delete(n.shown, id)
		n.mu.Unlock()
		if old != nil {
			old.Close()
		}
		if p.Count == 0 || !n.on() {
			return
		}
		note := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: "Agents need you on " + machine,
			Body: fmt.Sprintf("%d %s. Open tuios to answer.", p.Count, plural(p.Count, "item waits", "items wait")), Level: mygo.NotificationTimeSensitive})
		if err := note.Show(); err != nil {
			log.Printf("notify: %v", err)
			return
		}
		n.mu.Lock()
		n.shown[id], n.pushed[id] = note, true
		n.mu.Unlock()
		return
	}
	id := noteID(machine, p.ID)
	if p.Type == "close" {
		n.mu.Lock()
		old := n.shown[id]
		delete(n.shown, id)
		delete(n.items, id)
		delete(n.pushed, id)
		n.forgetLocked(id)
		n.mu.Unlock()
		if old == nil {
			old = mygo.NewNotification(mygo.NotificationOptions{ID: id})
		}
		old.Close()
		return
	}
	n.mu.Lock()
	_, shown := n.shown[id]
	front, pushed := n.inFront(), n.pushed[id]
	n.mu.Unlock()
	if p.Type != "open" || front || !n.on() || (shown && !pushed) {
		return
	}
	it := dc.AttentionItem{ID: p.ID, Kind: p.Kind, Session: p.Session, Window: p.Window, Harness: p.Harness, Name: p.Name,
		Summary: p.Summary, Risk: p.Risk, RequestID: p.RequestID, Options: p.Options}
	if it.Summary == "" {
		it.Summary = cmp.Or(p.Question, p.PlanHead)
	}
	r := phone.Row{Machine: machine, Item: &it, Since: time.Now().UnixNano()}
	n.mu.Lock()
	o := n.options(id, r)
	n.mu.Unlock()
	note := mygo.NewNotification(o)
	if err := note.Show(); err != nil {
		log.Printf("notify: %v", err)
		return
	}
	n.mu.Lock()
	n.shown[id], n.items[id], n.pushed[id] = note, r, true
	n.keepLocked(id, r)
	n.mu.Unlock()
}

type keptRow struct {
	Machine string           `json:"machine"`
	Item    dc.AttentionItem `json:"item"`
	Choices []string         `json:"choices,omitempty"`
}

func (n *notifier) keptLocked() map[string]keptRow {
	kept := map[string]keptRow{}
	if n.dir == "" {
		return kept
	}
	if data, err := os.ReadFile(filepath.Join(n.dir, "pushed.json")); err == nil {
		_ = json.Unmarshal(data, &kept)
	}
	return kept
}

func (n *notifier) writeKeptLocked(kept map[string]keptRow) {
	if n.dir == "" {
		return
	}
	data, _ := json.Marshal(kept)
	if err := os.WriteFile(filepath.Join(n.dir, "pushed.json"), data, 0o600); err != nil {
		log.Printf("notify: save: %v", err)
	}
}

func (n *notifier) keepLocked(id string, r phone.Row) {
	kept := n.keptLocked()
	kept[id] = keptRow{Machine: r.Machine, Item: *r.Item, Choices: n.choice[id]}
	n.writeKeptLocked(kept)
}

func (n *notifier) forgetLocked(id string) {
	kept := n.keptLocked()
	if _, ok := kept[id]; ok {
		delete(kept, id)
		n.writeKeptLocked(kept)
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func itoa(i int) string {
	return string(rune('0' + i))
}

func (n *notifier) action(id, action, text string) {
	n.mu.Lock()
	r, ok := n.items[id]
	choices := n.choice[id]
	if !ok {
		if k, found := n.keptLocked()[id]; found {
			it := k.Item
			r, ok, choices = phone.Row{Machine: k.Machine, Item: &it}, true, k.Choices
		}
	}
	n.mu.Unlock()
	if !ok || r.Item == nil {
		log.Printf("notify: %s for an item no longer shown", action)
		return
	}
	it := *r.Item
	go func() {
		var err error
		for try := 0; try < 20; try++ {
			if err = n.run(r, it, choices, action, text); err == nil || !phone.CanRetry(err) {
				break
			}
			time.Sleep(time.Second)
		}
		if err != nil {
			log.Printf("notify: %s on %s: %v", action, id, err)
			why := phone.AnswerWords(r.Machine, err)
			body := why
			if strings.TrimSpace(text) != "" && n.keep(r, text, why) == nil {
				body += " Your text is in the Inbox."
			}
			note := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: r.Name(), Body: body, Level: mygo.NotificationPassive})
			_ = note.Show()
			return
		}
		log.Printf("notify: %s on %s sent", action, id)
		n.mu.Lock()
		note := n.shown[id]
		delete(n.shown, id)
		n.forgetLocked(id)
		n.mu.Unlock()
		if note == nil {
			note = mygo.NewNotification(mygo.NotificationOptions{ID: id})
		}
		note.Close()
	}()
}

func (n *notifier) run(r phone.Row, it dc.AttentionItem, choices []string, action, text string) error {
	deny := func(why string) error {
		return n.b.Decide(r.Machine, it, dc.ApprovalReply{Decision: dc.DecideDeny, Message: why})
	}
	text = strings.TrimSpace(text)
	switch {
	case action == "allow":
		return n.b.Decide(r.Machine, it, dc.ApprovalReply{Decision: dc.DecideOnce})
	case action == "deny":
		return deny("")
	case action == "reply" && text != "":
		if it.Kind == dc.AttentionApproval || it.Kind == dc.AttentionPlan {
			return deny(text)
		}
		return n.answer(r.Machine, it, text, false)
	case strings.HasPrefix(action, "choice-"):
		i := int(action[len("choice-")] - '0')
		if i >= 0 && i < len(choices) {
			return n.answer(r.Machine, it, choices[i], true)
		}
	}
	return nil
}

func (n *notifier) answer(machine string, it dc.AttentionItem, words string, choice bool) error {
	if it.RequestID != "" {
		return n.b.AnswerAsk(machine, it, words)
	}
	p, err := n.b.Prompt(machine, it.Session, it.Window)
	if err != nil {
		return err
	}
	if !p.Found || !n.asked(machine, it) {
		return dc.ErrAnswerChanged
	}
	ans := dc.PromptAnswer{Action: "text", Value: words, PromptID: p.PromptID}
	if choice {
		if i := slices.IndexFunc(p.Options, func(o dc.PromptOption) bool { return o.Label == words }); i >= 0 {
			ans.Action, ans.Value = "choose", strconv.Itoa(p.Options[i].N)
		}
	}
	if !p.Offers(ans.Action) {
		return phone.ErrOpenPane
	}
	res, err := n.b.Answer(machine, it.Session, it.Window, ans)
	if err == nil && res.Stuck() {
		return phone.ErrOpenPane
	}
	return err
}

func (n *notifier) asked(machine string, it dc.AttentionItem) bool {
	var out struct {
		Items []dc.AttentionItem `json:"items"`
	}
	if n.b.Call(machine, "list-attention", nil, &out) != nil {
		return false
	}
	return slices.ContainsFunc(out.Items, func(x dc.AttentionItem) bool {
		return x.ID == it.ID && x.Kind == it.Kind && (it.Summary == "" || x.Summary == it.Summary)
	})
}
