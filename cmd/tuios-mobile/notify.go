package main

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/lockcard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type note struct {
	mygo.NotificationOptions
	lock *mygo.NotificationOptions
	bare *mygo.NotificationOptions
	full bool
}

func (o note) single() (mygo.NotificationOptions, bool) {
	short := cmp.Or(o.lock, o.bare)
	switch {
	case !o.full && short == nil:
		return mygo.NotificationOptions{}, false
	case !o.full:
		return *short, true
	case o.lock == nil:
		return o.NotificationOptions, true
	}
	out := o.NotificationOptions
	out.Actions = slices.Clone(out.Actions)
	for i, x := range out.Actions {
		if j := slices.IndexFunc(o.lock.Actions, func(y mygo.NotificationAction) bool { return y.ID == x.ID }); j >= 0 {
			out.Actions[i].Authenticate = o.lock.Actions[j].Authenticate
		}
	}
	return out, true
}

type tray interface {
	show(o note) error
	close(id string)
}

type systemTray struct{}

func (systemTray) show(o note) error {
	if lockcard.Here() {
		return lockcard.Show(o.NotificationOptions, o.lock)
	}
	one, ok := o.single()
	if !ok {
		mygo.NewNotification(mygo.NotificationOptions{ID: o.ID}).Close()
		return nil
	}
	if one.Silent {
		one.Level = mygo.NotificationPassive
	}
	err := mygo.NewNotification(one).Show()
	log.Printf("notify: a message to the system, silent %v: %v", one.Silent, err)
	return err
}

func (systemTray) close(id string) {
	if lockcard.Here() {
		lockcard.Close(id)
		return
	}
	mygo.NewNotification(mygo.NotificationOptions{ID: id}).Close()
}

type screen interface {
	OnScreen(machine, id string) (on, known bool)
	LooksAt(machine, session, window string) bool
	OpenAlert(r phone.Row)
	KeepUnsent(r phone.Row, text, why string) error
}

type alert struct {
	Machine  string           `json:"machine"`
	Item     dc.AttentionItem `json:"item"`
	Prompt   *dc.Prompt       `json:"prompt,omitempty"`
	Cut      bool             `json:"cut,omitempty"`
	Shown    bool             `json:"shown,omitempty"`
	Seen     bool             `json:"seen,omitempty"`
	Answered bool             `json:"answered,omitempty"`
	Text     string           `json:"text,omitempty"`
	Count    int              `json:"count,omitempty"`
	Rule     phone.LockRule   `json:"rule,omitzero"`

	Daemon string `json:"daemon,omitempty"`

	agent  *dc.Agent
	asking bool
}

func (a *alert) row() phone.Row {
	it := a.Item
	r := phone.Row{Machine: a.Machine, Agent: a.agent, Item: &it, Since: it.Since, Daemon: a.Daemon}
	return r
}

type keptAlerts struct {
	Alerts map[string]*alert `json:"alerts"`
	Quiet  map[string]bool   `json:"quiet,omitempty"`
	Own    []ownRequest      `json:"own,omitempty"`

	Past map[string]dc.AttentionItem `json:"past,omitempty"`

	Replies map[string]*alert `json:"replies,omitempty"`
}

type ownRequest struct {
	Machine string `json:"machine"`
	Request string `json:"request"`
	Item    string `json:"item,omitempty"`
	At      int64  `json:"at"`
}

type heldPush struct {
	machine string
	p       pushPayload
}

type notifier struct {
	b     phone.Backend
	ui    screen
	tray  tray
	on    func() bool
	known func() bool
	lock  func() phone.LockRule
	path  string

	disabled func() bool
	wants    func(machine string, it *dc.AttentionItem) bool
	muted    func(r phone.Row)
	most     int
	own      map[string]bool

	work   sync.WaitGroup
	mu     sync.Mutex
	front  bool
	seen   bool
	kept   keptAlerts
	saved  []byte
	due    map[string]*note
	busy   map[string]bool
	asks   map[string]int
	held   []heldPush
	opened map[string]bool

	retry    time.Duration
	answered func(phone.Row)
	live     func(hide bool)
	cards    func() bool
	holds    func(phone.AgentKey) bool
	moved    func()
	news     bool
	awake    func() func()
	handled  func(ask string)
	asked    map[string]phone.AgentKey
	replies  map[phone.AgentKey]cardReply
}

func newNotifier(b phone.Backend, ui screen, tr tray, dir string, on func() bool) *notifier {
	n := &notifier{b: b, ui: ui, tray: tr, on: on, path: filepath.Join(dir, "alerts.json"), front: true, retry: time.Second, most: alertRoom, own: map[string]bool{},
		lock: func() phone.LockRule { return phone.LockRule{} }, due: map[string]*note{}, busy: map[string]bool{}, asks: map[string]int{}, opened: map[string]bool{}, asked: map[string]phone.AgentKey{}, replies: map[phone.AgentKey]cardReply{}}
	if data, err := os.ReadFile(n.path); err == nil {
		_ = json.Unmarshal(data, &n.kept)
	}
	if n.kept.Alerts == nil {
		n.kept.Alerts = map[string]*alert{}
	}
	if n.kept.Quiet == nil {
		n.kept.Quiet = map[string]bool{}
	}
	if n.kept.Past == nil {
		n.kept.Past = map[string]dc.AttentionItem{}
	}
	maps.DeleteFunc(n.kept.Alerts, func(_ string, a *alert) bool { return a == nil })
	left := func(a *alert) bool {
		return n.keep(a, a.Text, "The app closed before "+a.Machine+" confirmed this text. Look at the terminal before you send it again.")
	}
	for _, a := range n.kept.Alerts {
		if a.Text != "" && left(a) {
			a.Text = ""
		}
	}
	maps.DeleteFunc(n.kept.Replies, func(_ string, a *alert) bool { return a == nil || a.Text == "" || left(a) })
	if n.kept.Replies == nil {
		n.kept.Replies = map[string]*alert{}
	}
	n.mu.Lock()
	n.saveLocked()
	n.mu.Unlock()
	return n
}

func (n *notifier) watch() {
	mygo.App.OnDidBecomeActive(func() { n.setFront(true) })
	mygo.App.OnDidResignActive(func() { n.setFront(false) })
}

func (n *notifier) saveLocked() {
	data, err := json.Marshal(n.kept)
	if err != nil || string(data) == string(n.saved) {
		return
	}
	if err := writeKept(filepath.Dir(n.path), strings.TrimSuffix(filepath.Base(n.path), ".json"), data); err != nil {
		log.Printf("notify: save: %v", err)
		return
	}
	n.saved, n.news = data, true
}

func (n *notifier) setFront(front bool) {
	n.mu.Lock()
	if !front && n.inFront() {
		for _, a := range n.kept.Alerts {
			if on, _ := n.ui.OnScreen(a.Machine, a.Item.ID); on && a.Count == 0 {
				a.Seen = true
			}
		}
	}
	if !front {
		clear(n.opened)
	}
	n.front, n.seen = front, true
	n.mu.Unlock()
	n.work.Go(n.sync)
}

func (n *notifier) flush() {
	n.mu.Lock()
	news := n.news
	n.news = false
	n.mu.Unlock()
	if news && n.moved != nil {
		go n.moved()
	}
	for {
		n.mu.Lock()
		id, found := "", false
		for k := range n.due {
			if !n.busy[k] {
				id, found = k, true
				break
			}
		}
		if !found {
			n.mu.Unlock()
			return
		}
		o := n.due[id]
		delete(n.due, id)
		n.busy[id] = true
		n.mu.Unlock()
		var err error
		if o == nil || n.disabled != nil && n.disabled() {
			n.tray.close(id)
		} else if err = n.tray.show(*o); err != nil {
			log.Printf("notify: %v", err)
		}
		n.mu.Lock()
		delete(n.busy, id)
		if a := n.kept.Alerts[id]; err != nil && a != nil {
			a.Shown = false
		}
		n.mu.Unlock()
	}
}

func (n *notifier) hideLocked(id string) { n.due[id] = nil }

const (
	ownKept       = time.Minute
	accessMachine = "machine"
)

func (n *notifier) ask(machine string) (done func(request string)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asks[machine]++
	return func(request string) {
		n.mu.Lock()
		n.asks[machine]--
		if request != "" && !n.ownLocked(machine, request, "") {
			n.kept.Own = append(n.kept.Own, ownRequest{Machine: machine, Request: request, At: time.Now().UnixNano()})
		}
		held := n.held
		n.held = nil
		n.saveLocked()
		n.mu.Unlock()
		for _, h := range held {
			n.fromPush(h.machine, h.p)
		}
		n.sync()
	}
}

func (n *notifier) ownLocked(machine, request, item string) bool {
	i := slices.IndexFunc(n.kept.Own, func(o ownRequest) bool { return o.Machine == machine && o.Request == request })
	if i < 0 || request == "" {
		return false
	}
	if item != "" {
		n.kept.Own[i].Item = item
	}
	return true
}

func (n *notifier) forgetOwnLocked(live map[string]liveItem, known, fresh map[string]bool) {
	n.kept.Own = slices.DeleteFunc(n.kept.Own, func(o ownRequest) bool {
		if !known[o.Machine] || !fresh[o.Machine] {
			return !known[o.Machine]
		}
		for _, l := range live {
			if l.machine == o.Machine && l.item.RequestID == o.Request {
				return false
			}
		}
		return o.Item != "" || time.Since(time.Unix(0, o.At)) > ownKept
	})
}

func (n *notifier) inFront() bool { return n.front && n.seen }

func noteID(machine, item string) string { return "tuios:" + machine + ":" + item }

const waitingItem = "waiting"

func sameRequest(a, b dc.AttentionItem, cut bool) bool {
	if a.Kind != b.Kind || a.RequestID != b.RequestID || a.PlanSHA != "" && a.PlanSHA != b.PlanSHA {
		return false
	}
	return cut || a.RequestID != "" || a.Summary == "" || a.Summary == b.Summary
}

type liveItem struct {
	rings   bool
	machine string
	daemon  string
	item    dc.AttentionItem
	agent   *dc.Agent
}

func (n *notifier) tracks() bool { return n.on() || n.cards != nil && n.cards() }

func (n *notifier) rings(machine string, it *dc.AttentionItem) bool {
	if n.wants == nil {
		return n.on() && phone.Alerts(it)
	}
	return n.on() && n.wants(machine, it)
}

func (n *notifier) counts(machine string) bool {
	return n.rings(machine, &dc.AttentionItem{Kind: dc.AttentionApproval})
}

func itemKey(it *dc.AttentionItem) string {
	id := it.ID
	if it.Host != "" {
		id = strings.TrimPrefix(id, it.Host+":")
	}
	return id + "\x00" + it.Session + "\x00" + it.Window
}

func (n *notifier) onceLocked(live map[string]liveItem) {
	keys := map[string]bool{}
	for _, l := range live {
		keys[itemKey(&l.item)] = true
		if l.item.Host == "" {
			n.own[itemKey(&l.item)] = true
		}
	}
	maps.DeleteFunc(n.own, func(k string, _ bool) bool { return !keys[k] })
	maps.DeleteFunc(live, func(_ string, l liveItem) bool { return l.item.Host != "" && n.own[itemKey(&l.item)] })
}

func (n *notifier) pastLocked(live map[string]liveItem, known, fresh map[string]bool) {
	for id, l := range live {
		was, past := n.kept.Past[id]
		if past {
			ended := was.RequestID != "" && l.item.RequestID == "" && was.Kind == l.item.Kind
			past = ended || sameRequest(was, l.item, false)
		}
		if past || !l.rings {
			n.kept.Past[id] = dc.AttentionItem{Kind: l.item.Kind, RequestID: l.item.RequestID, PlanSHA: l.item.PlanSHA, Summary: l.item.Summary}
			l.rings = false
			live[id] = l
			continue
		}
		delete(n.kept.Past, id)
	}
	maps.DeleteFunc(n.kept.Past, func(id string, _ dc.AttentionItem) bool {
		if _, open := live[id]; open {
			return false
		}
		for machine := range known {
			if strings.HasPrefix(id, noteID(machine, "")) {
				return fresh[machine]
			}
		}
		return true
	})
}

func (n *notifier) onCard(a *alert) bool {
	return n.holds != nil && !n.inFront() && a.Item.Window != "" && n.holds(phone.AgentKey{Machine: a.Machine, Session: a.Item.Session, Window: a.Item.Window})
}

func (n *notifier) sync() {
	if n.known != nil && !n.known() && (n.disabled == nil || !n.disabled()) {
		return
	}
	defer n.flush()
	n.mu.Lock()
	defer n.mu.Unlock()
	defer n.saveLocked()
	tracks := n.tracks()
	live := map[string]liveItem{}
	known, fresh := map[string]bool{}, map[string]bool{}
	for _, m := range n.b.Snapshot().Machines {
		if m.State.AgentsDisabled {
			continue
		}
		known[m.Name], fresh[m.Name] = true, m.State.Fresh()
		for _, it := range m.State.Items {
			if !fresh[m.Name] || phone.GroupOfAlert(&it) == phone.AlertNever {
				continue
			}
			l := liveItem{rings: n.rings(m.Name, &it), machine: m.Name, daemon: m.State.Daemon, item: it}
			for i := range m.State.Agents {
				if ag := m.State.Agents[i]; it.Window != "" && ag.Session == it.Session && ag.Window == it.Window {
					l.agent = &ag
				}
			}
			live[noteID(m.Name, it.ID)] = l
		}
	}

	n.onceLocked(live)
	n.pastLocked(live, known, fresh)
	front, moved := n.inFront(), map[string]bool{}
	for id, a := range n.kept.Alerts {
		if a.Count == 0 && (a.Shown || a.Seen) {
			moved[itemKey(&a.Item)] = true
		}
		if a.Count > 0 {
			if !n.counts(a.Machine) || !known[a.Machine] {
				n.dropLocked(id)
			}
			continue
		}
		l, open := live[id]
		switch {
		case !tracks || !known[a.Machine]:
			n.dropLocked(id)
		case !fresh[a.Machine]:
			_, past := n.kept.Past[id]
			if n.rings(a.Machine, &a.Item) && !past && !front && a.Seen && !a.Shown && !a.Answered && !n.kept.Quiet[a.Machine] && !n.onCard(a) && !n.opened[id] {
				n.showLocked(id, a, true)
			}
		case !open:
			n.dropLocked(id)
		case !sameRequest(a.Item, l.item, a.Cut):
			ended := a.Item.RequestID != "" && l.item.RequestID == "" && a.Item.Kind == l.item.Kind
			if a.Shown {
				n.hideLocked(id)
			}
			n.kept.Alerts[id] = &alert{Machine: a.Machine, Item: l.item, Daemon: l.daemon, Seen: ended}
		default:
			if a.Cut {
				a.Cut, a.Prompt = false, nil
			}
			a.Item, a.Daemon = l.item, l.daemon
		}
	}
	for machine := range n.kept.Quiet {
		if !known[machine] {
			delete(n.kept.Quiet, machine)
		}
	}
	n.forgetOwnLocked(live, known, fresh)
	if !tracks {
		return
	}
	waiting, news := map[string]int{}, map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(live)) {
		l := live[id]
		if n.ownLocked(l.machine, l.item.RequestID, l.item.ID) {
			n.dropLocked(id)
			continue
		}
		if n.asks[l.machine] > 0 && l.item.Access != nil && l.item.Access.Kind == accessMachine {
			continue
		}
		if !l.rings && !phone.Alerts(&l.item) {
			n.dropLocked(id)
			continue
		}
		a := n.kept.Alerts[id]
		if a == nil {
			if !n.seen {
				continue
			}
			a = &alert{Machine: l.machine, Item: l.item, Daemon: l.daemon, Seen: moved[itemKey(&l.item)]}
			n.kept.Alerts[id] = a
		}
		a.agent = l.agent
		if a.Answered {
			continue
		}
		if n.opened[id] {
			if a.Shown {
				n.hideLocked(id)
			}
			a.Seen, a.Shown = true, false
			if looked, _ := n.ui.OnScreen(l.machine, l.item.ID); looked {
				delete(n.opened, id)
			}
			continue
		}
		a.Seen = a.Seen || front
		if front {
			if a.Shown {
				n.hideLocked(id)
				a.Shown = false
			}
			continue
		}
		if n.kept.Quiet[l.machine] {
			if a.Shown {
				n.hideLocked(id)
				a.Shown = false
			}
			if l.rings && phone.Alerts(&l.item) {
				waiting[l.machine]++
				news[l.machine] = news[l.machine] || !a.Seen
			}
			continue
		}
		held := n.onCard(a)
		if a.asking || a.Shown && a.Rule == n.lock() && l.rings && !held {
			continue
		}
		if a.Shown {
			a.Seen = true
		}
		if a.Shown && (held || !l.rings) {
			n.hideLocked(id)
			a.Shown = false
		}
		if a.Prompt == nil && phone.AlertReads(&a.Item) {
			a.asking = true
			it := a.Item
			n.work.Go(func() { n.read(id, a, it) })
			continue
		}
		if held {
			a.Seen = true
			continue
		}
		if l.rings {
			n.showLocked(id, a, a.Seen)
		}
	}
	for machine := range n.kept.Quiet {
		if n.counts(machine) && fresh[machine] && (front || n.seen) {
			n.waitingLocked(machine, waiting[machine], news[machine])
		}
	}
}

func (n *notifier) read(id string, a *alert, it dc.AttentionItem) {
	p, err := n.b.Prompt(a.Machine, it.Session, it.Window)
	if err == nil && !p.Found {
		time.Sleep(n.retry)
		p, err = n.b.Prompt(a.Machine, it.Session, it.Window)
	}
	n.mu.Lock()
	a.asking = false
	if err != nil {
		p = dc.Prompt{}
		log.Printf("notify: read %s: %v", id, err)
	}
	a.Prompt = &p
	n.mu.Unlock()
	n.sync()
}

func (n *notifier) dropLocked(id string) {
	if a := n.kept.Alerts[id]; a != nil && a.Shown {
		n.hideLocked(id)
	}
	delete(n.kept.Alerts, id)
}

func (n *notifier) waitingLocked(machine string, count int, loud bool) {
	id := noteID(machine, waitingItem)
	a := n.kept.Alerts[id]
	if count == 0 {
		if a != nil {
			n.dropLocked(id)
		}
		return
	}
	was := 0
	if a != nil {
		was = a.Count
	}
	if was == count {
		return
	}
	o := mygo.NotificationOptions{ID: id, Title: "Agents need you on " + machine, Level: mygo.NotificationTimeSensitive, Silent: !loud && count < was,
		Body: fmt.Sprintf("%d %s. Open tuios to answer.", count, plural(count, "request waits", "requests wait"))}
	n.due[id] = &note{NotificationOptions: o}
	if n.lock().Show != phone.LockNothing {
		n.due[id].lock = &o
	}
	n.kept.Alerts[id] = &alert{Machine: machine, Count: count, Shown: true}
}

func (n *notifier) showLocked(id string, a *alert, silent bool) {
	r := a.row()
	al := phone.AlertFor(r, a.Prompt, a.Cut)
	for _, m := range n.b.Snapshot().Machines {
		if m.Name == r.Machine {
			al = al.HeldTo(m.Name, m.Rights)
		}
	}
	a.Rule = n.lock()
	next := &note{NotificationOptions: noteOf(id, al, silent), full: a.Rule.Show == phone.LockFull}
	n.offerMute(&next.NotificationOptions, a)
	where := r.Session() + " on " + r.Machine
	next.Subtitle = where
	if short, ok := al.Locked(r, a.Rule); ok {
		o := noteOf(id, short, silent)
		if a.Rule.Show == phone.LockFull {
			o.Subtitle = where
		}
		n.offerMute(&o, a)
		next.lock = &o
	}
	n.due[id], a.Shown = next, true
}

const alertRoom = 3

func (n *notifier) offerMute(o *mygo.NotificationOptions, a *alert) {
	if n.muted != nil && a.Item.Window != "" && len(o.Actions) < n.most {
		o.Actions = append(o.Actions, mygo.NotificationAction{ID: phone.AlertMute, Title: "Mute this agent", Authenticate: true})
	}
}

func (n *notifier) mute(id string) {
	n.mu.Lock()
	a := n.kept.Alerts[id]
	if a == nil || a.Count > 0 || n.muted == nil {
		n.mu.Unlock()
		return
	}
	n.hideLocked(id)
	a.Shown, a.Seen = false, true
	r := a.row()
	n.saveLocked()
	n.mu.Unlock()
	n.flush()
	n.muted(r)
}

func noteOf(id string, al phone.Alert, silent bool) mygo.NotificationOptions {
	o := mygo.NotificationOptions{ID: id, Title: al.Title, Body: al.Body, Silent: silent, Level: mygo.NotificationTimeSensitive}
	if al.News {
		o.Level = mygo.NotificationActive
	}
	for _, x := range al.Actions {
		act := mygo.NotificationAction{ID: x.ID, Title: x.Label, Destructive: x.Refuses, Authenticate: !x.Unlocked, Foreground: x.ID == phone.AlertOpen}
		if x.Hint != "" {
			act.Destructive, act.Input = false, &mygo.NotificationInput{Placeholder: x.Hint, Button: "Send"}
		}
		o.Actions = append(o.Actions, act)
	}
	return o
}

func (n *notifier) fromPush(machine string, p pushPayload) {
	defer n.flush()
	n.mu.Lock()
	defer n.mu.Unlock()
	defer n.saveLocked()
	on, fresh := n.on(), false
	for _, m := range n.b.Snapshot().Machines {
		if m.Name == machine && m.State.AgentsDisabled {
			return
		}
		fresh = fresh || m.Name == machine && m.State.Fresh()
	}
	if p.ContentFree {
		n.kept.Quiet[machine] = true
		if p.Type == "close" {
			n.kept.Own = slices.DeleteFunc(n.kept.Own, func(o ownRequest) bool { return o.Machine == machine && o.Item == p.ID })
		}
		for _, o := range n.kept.Own {
			if o.Machine == machine && o.Item != "" {
				p.Count = max(0, p.Count-1)
			}
		}
		for id, a := range n.kept.Alerts {
			if a.Machine == machine && a.Count == 0 && a.Shown {
				n.hideLocked(id)
				a.Shown = false
			}
		}
		if p.Count == 0 || n.counts(machine) && !(n.inFront() && fresh) {
			n.waitingLocked(machine, p.Count, p.Type == "open")
		}
		return
	}
	if n.kept.Quiet[machine] {
		delete(n.kept.Quiet, machine)
		n.waitingLocked(machine, 0, false)
	}
	id := noteID(machine, p.ID)
	if p.Type == "close" {
		n.hideLocked(id)
		delete(n.kept.Alerts, id)
		return
	}
	if p.Type != "open" || !on || n.inFront() && fresh {
		return
	}
	it := dc.AttentionItem{ID: p.ID, Kind: p.Kind, Host: p.Host, Session: p.Session, Window: p.Window, Harness: p.Harness, Name: p.Name,
		Summary: p.Summary, Risk: p.Risk, RequestID: p.RequestID, HeldEdit: p.HeldEdit, Options: p.Options, Since: time.Now().UnixNano()}
	if !n.rings(machine, &it) {
		return
	}
	if was, past := n.kept.Past[id]; past && sameRequest(was, it, p.Truncated || p.PlanHead != "") {
		return
	}
	for other, a := range n.kept.Alerts {
		if other != id && a.Count == 0 && a.Shown && itemKey(&a.Item) == itemKey(&it) {
			return
		}
	}
	if n.asks[machine] > 0 && it.Kind == dc.AttentionAsk && it.Window == "" {
		n.held = append(n.held, heldPush{machine, p})
		return
	}
	if n.ownLocked(machine, it.RequestID, it.ID) {
		return
	}
	it.Summary = cmp.Or(it.Summary, p.Question)
	if p.PlanHead != "" {
		it.Summary = p.PlanHead
	}
	a := n.kept.Alerts[id]
	if a != nil && sameRequest(a.Item, it, a.Cut || p.Truncated || p.PlanHead != "") {
		return
	}
	next := &alert{Machine: machine, Item: it, Cut: p.Truncated}
	if phone.AlertReads(&it) {
		pr := dc.Prompt{Found: p.PromptID != "", PromptID: p.PromptID, Message: p.Question, Actions: p.Actions}
		for _, c := range p.Choices {
			pr.Options = append(pr.Options, dc.PromptOption{N: c.N, Label: c.Label})
		}
		next.Prompt = &pr
	}
	n.kept.Alerts[id] = next
	if n.opened[id] || n.inFront() && n.ui.LooksAt(machine, it.Session, it.Window) {
		next.Seen = true
		if a != nil && a.Shown {
			n.hideLocked(id)
		}
		return
	}
	n.showLocked(id, next, a != nil && a.Item.RequestID != "" && it.RequestID == "")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (n *notifier) keep(a *alert, text, why string) bool {
	err := n.ui.KeepUnsent(a.row(), text, why)
	if err != nil {
		log.Printf("notify: keep the text: %v", err)
	}
	return err == nil
}

func (n *notifier) tapped(id string) {
	log.Printf("notify: a touch on a message")
	if id == livecard.ID {
		n.live(false)
		return
	}
	n.mu.Lock()
	a := n.kept.Alerts[id]
	n.opened[id] = true
	var r phone.Row
	if a != nil {
		a.Seen = true
		if r = a.row(); a.Count > 0 {
			r.Item = nil
			delete(n.kept.Alerts, id)
		}
		n.saveLocked()
	}
	n.mu.Unlock()
	if a == nil {
		for _, m := range n.b.Snapshot().Machines {
			if item, ok := strings.CutPrefix(id, noteID(m.Name, "")); ok && item != waitingItem {
				r = phone.Row{Machine: m.Name, Item: &dc.AttentionItem{ID: item}}
			}
		}
	}
	n.ui.OpenAlert(r)
}

func (n *notifier) action(id, action, text string) {
	if n.disabled != nil && n.disabled() {
		if action == phone.AlertOpen {
			n.tapped(id)
		}
		return
	}
	if id == livecard.ID {
		if action == livecard.Allow || action == livecard.Deny {
			n.cardAnswer(text, action)
			return
		}
		n.live(action == livecard.Hide)
		return
	}
	switch action {
	case phone.AlertOpen:
		n.tapped(id)
		return
	case phone.AlertMute:
		n.mute(id)
		return
	}
	text = strings.TrimSpace(text)
	n.mu.Lock()
	a := n.kept.Alerts[id]
	if a == nil || a.Answered {
		n.mu.Unlock()
		log.Printf("notify: %s for a request that is closed or answered", action)
		switch {
		case a == nil && text == "":
			n.say(id, tooLate, "The request is closed. Nothing was sent.", "")
		case text != "" && (a == nil || !n.keep(a, text, "You answered this request already.")):
			n.say(id, "Not sent", "The request is closed.", text)
		}
		return
	}
	a.Answered, a.Shown = true, true
	reply := id + " " + rand.Text()
	if text != "" {
		n.kept.Replies[reply] = &alert{Machine: a.Machine, Item: a.Item, Daemon: a.Daemon, Text: text}
	}
	n.saveLocked()
	name := a.row().Name()
	n.mu.Unlock()
	n.work.Go(func() {
		n.say(id, name, "Sending your answer", "")
		r, err := n.send(a, action, text)
		if err == nil {
			log.Printf("notify: %s on %s sent", action, id)
			if n.answered != nil {
				n.answered(r)
			}
			n.mu.Lock()
			a.Shown = false
			delete(n.kept.Replies, reply)
			n.hideLocked(id)
			n.saveLocked()
			n.mu.Unlock()
			n.flush()
			return
		}
		log.Printf("notify: %s on %s: %v", action, id, err)
		body := phone.AnswerWords(r.Machine, err)
		if text != "" && n.keep(a, text, body) {
			body += " Your text is in the Inbox."
			n.mu.Lock()
			delete(n.kept.Replies, reply)
			n.saveLocked()
			n.mu.Unlock()
		}
		title := r.Name()
		if phone.TooLate(err) {
			title = tooLate
		}
		n.say(id, title, body, "")
	})
}

func (n *notifier) send(a *alert, action, text string) (r phone.Row, err error) {
	n.mu.Lock()
	r, p, cut := a.row(), a.Prompt, a.Cut
	n.mu.Unlock()
	for range 20 {
		if err = phone.AnswerAlert(n.b, r, p, cut, action, text); err == nil || !phone.CanRetry(err) {
			break
		}
		time.Sleep(n.retry)
	}
	return r, err
}

const tooLate = "Your answer came too late"

func (n *notifier) say(id, title, body, text string) {
	bare := mygo.NotificationOptions{ID: id, Title: title, Body: body, Level: mygo.NotificationPassive}
	o := bare
	if text != "" {
		o.Body += " Your text: " + text
	}
	n.mu.Lock()
	show := n.lock().Show
	n.due[id] = &note{NotificationOptions: o, bare: &bare, full: show == phone.LockFull}
	if text == "" && show != phone.LockNothing {
		n.due[id].lock = &o
	}
	n.mu.Unlock()
	n.flush()
}
