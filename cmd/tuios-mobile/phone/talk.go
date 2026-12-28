package phone

import (
	"errors"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	talksKept   = 8
	talkRetry   = 5 * time.Second
	talkNearTop = 4
	talkWidth   = 720
	whyWidth    = 520
)

// talk is the conversation of one agent as the app holds it. The main thread
// alone reads and writes it, and App.change shows what changed.
type talk struct {
	r     Route
	conv  appui.Conversation
	list  *ui.ListElement[turn, string]
	marks messageMarks
	queue talkQueue
	mail  helperMail
	// open are the folds that the person touched, by key, and opens the ones
	// that the app opens by itself.
	open, opens map[string]bool
	// folds goes up each time a fold that holds rows changes.
	folds int
	// beside is the step that shows in full beside the conversation.
	beside string
	// live is the step that ran when its row was last drawn.
	live string
	// reading is set while the person reads what came before, and the bars
	// give their room to the text.
	reading *ui.Signal[bool]
	bars    *talkBars
	// focus goes up to put the keyboard on the message box.
	focus *ui.Signal[int]
	// pick is the text that shows in the sheet of picks.
	pick  *ui.Signal[picked]
	picks *ui.Signal[bool]
	// waits, helpers, plans and comments are set while the sheet of that list
	// shows. The page itself has one line for each.
	waits, helpers, plans, comments *ui.Signal[bool]
	// asking is set while a question shows over the message box.
	asking *ui.Signal[bool]
	// page is the size of the page.
	page func() ui.Size

	busy, tried, again bool
	gated, saved       bool
	// round goes up after each read, and when it is time to try again.
	round   int
	mark    uint64
	stateAt int64
	retryAt time.Time
	failed  string
	// failedOn is the connection of the read that failed.
	failedOn int
	why      *whyNot
	// shut is the end that the app saw for the agent, on a list of its
	// machine that was new then. It stays without a link.
	shut shutKind

	shape turnShape
	rows  []turn
	at    map[string]*talkRow
	// kept are the rows of the turns that ended, by their first block.
	kept        map[string]keptTurn
	takes       int
	rowRevision int
	used        uint64
}

// talkOf is the conversation of the agent at r. The app keeps the last few, so
// that a page that opens again shows at once.
func (a *App) talkOf(r Route) *talk {
	k := r.key()
	t := a.talks[k]
	if t == nil {
		t = &talk{r: r, open: map[string]bool{}, opens: map[string]bool{}, reading: ui.NewSignal(false), focus: ui.NewSignal(0), pick: ui.NewSignal(picked{}), picks: ui.NewSignal(false), waits: ui.NewSignal(false), helpers: ui.NewSignal(false), plans: ui.NewSignal(false), comments: ui.NewSignal(false), asking: ui.NewSignal(false), page: func() ui.Size { return ui.Size{} }}
		a.restoreTalk(t)
		a.talks[k] = t
	}
	a.talkUses++
	t.used = a.talkUses
	if t.r.Title == "" {
		t.r.Title = r.Title
	}
	for len(a.talks) > talksKept {
		oldest := ""
		for k, x := range a.talks {
			if x != t && (oldest == "" || x.used < a.talks[oldest].used) {
				oldest = k
			}
		}
		delete(a.talks, oldest)
	}
	a.promoteTalk(r)
	return t
}

// rowAt is the agent at r with its question. Its Agent is nil when the machine
// does not list it. In a view, call a.on first.
func (a *App) rowAt(r Route) Row {
	row := Row{Machine: r.Machine}
	m := a.machineOf(r.Machine)
	if m == nil {
		return row
	}
	for i := range m.State.Agents {
		ag := &m.State.Agents[i]
		if ag.Host != "" || ag.Window != r.Window || r.Session != "" && ag.Session != r.Session {
			continue
		}
		row.Agent, row.State, row.Since = ag, ag.State, ag.StateAt
		break
	}
	for i := range m.State.Items {
		it := &m.State.Items[i]
		if it.Window == r.Window && r.Window != "" && (r.Session == "" || it.Session == r.Session) && (row.Item == nil || appui.NeedsItem(it) && !appui.NeedsItem(row.Item)) {
			row.Item = it
		}
	}
	if row.Item != nil {
		row.Since = row.Item.Since
	}
	return row
}

// asksAt reports whether the agent at r has an open question, also behind mail
// or another item of its pane.
func asksAt(m *Machine, r Route) bool {
	return m != nil && r.Window != "" && slices.ContainsFunc(m.State.Items, func(it dc.AttentionItem) bool {
		return it.Host == "" && it.Window == r.Window && (r.Session == "" || it.Session == r.Session) && waitsForAnswer(&it)
	})
}

func (a *App) nameAt(r Route) string {
	if ag := a.rowAt(r).Agent; ag != nil && ag.Name != "" {
		return ag.Name
	}
	return r.Title
}

func (a *App) works(r Route) bool { return a.rowAt(r).State == dc.AgentWorking }

func (a *App) isUp(machine string) bool {
	m := a.machineOf(machine)
	return m != nil && m.Up()
}

// onTop reports whether the page of the agent at r is the one that shows. A
// binding that calls it follows it.
func (a *App) onTop(r Route) bool {
	top, over := a.top()
	return over && top.key() == r.key()
}

type talkNeed struct {
	shows, up, gated bool
	mark             uint64
	stateAt          int64
	round            int
	link             int
}

// followTalk reads the conversation while its page shows: once at first, and
// again each time the machine says that it went on.
func (a *App) followTalk(t *talk) {
	ui.Watch(func() talkNeed {
		a.on()
		n := talkNeed{shows: a.onTop(t.r) && !a.away.Get(), up: a.isUp(t.r.Machine), round: t.round, link: a.linkNo(t.r.Machine), gated: len(a.grantOf(t.r.Machine, "transcripts").Missing) > 0, stateAt: a.rowAt(t.r).Since}
		if m := a.machineOf(t.r.Machine); m != nil {
			n.mark = m.State.Mark(t.r.Window)
		}
		return n
	}, func(n, _ talkNeed) {
		if n.shows && n.up && !t.busy {
			a.readOn(t, n)
		}
	})
}

func (a *App) readOn(t *talk, n talkNeed) {
	r := t.r
	if n.gated {
		if !t.gated {
			t.gated = true
			a.later(func() {
				a.refuseTalk(t, missingGrant(r.Machine, r.Machine+" does not let this device read conversations.", a.grantOf(r.Machine, "transcripts")))
			})
		}
		if t.again {
			t.again = false
			go a.B.AskRights(r.Machine)
		}
		return
	}
	if t.gated {
		t.gated, t.why, t.again = false, nil, true
	}
	due := t.failed != "" && (n.link != t.failedOn || !a.now().Before(t.retryAt))
	if !t.tried || t.again || n.mark != t.mark || due || t.why != nil && t.why.wait && n.stateAt != t.stateAt {
		t.tried, t.again, t.mark, t.stateAt = true, false, n.mark, n.stateAt
		a.readTalk(t, t.conv.Cursor(), "")
	}
}

func (a *App) refuseTalk(t *talk, why *whyNot) {
	t.conv.Clear()
	t.takes++
	t.rowRevision++
	t.saved = false
	a.saveTalk(t)
	t.marks = messageMarks{}
	t.why, t.failed = why, ""
}

// readTalk reads the page after or before a cursor, or the newest one.
func (a *App) readTalk(t *talk, after, before string) {
	t.busy = true
	r := t.r
	fetch(a, r.Machine, func() (appui.Page, error) {
		return a.B.Transcript(r.Machine, r.Session, r.Window, after, before)
	}, func(p appui.Page, err error) {
		t.busy = false
		t.round++
		if a.talks[t.r.key()] != t {
			return
		}
		if err != nil {
			if why := whyNoTalk(r, err); why != nil {
				a.refuseTalk(t, why)
				return
			}
			t.failed, t.retryAt, t.failedOn = err.Error(), a.now().Add(talkRetry), a.linkNo(r.Machine)
			a.after(talkRetry, func() {
				if t.failed != "" {
					a.change(func() { t.round++ })
				}
			})
			return
		}
		a.takeTalk(t, p, after, before)
	})
}

func (a *App) takeTalk(t *talk, p appui.Page, after, before string) {
	t.why, t.failed = nil, ""
	t.takes++
	if !t.conv.Loaded() || p.Reset || t.saved || len(p.Entries) != 0 {
		t.rowRevision++
	}
	if p.Reset {
		t.marks = messageMarks{}
	}
	if before != "" {
		t.marks.older = false
		t.conv.TakeOlder(p)
		return
	}
	if t.saved {
		t.saved = false
		p.Reset = true
	}
	if t.conv.Take(p) > 0 && t.list != nil && ui.Untrack(t.list.AtEnd) {
		t.marks.current = ""
	}
	if after == "" || p.Reset || len(p.Entries) > 0 {
		a.saveTalk(t)
	}
	t.again = after != "" && p.More && len(p.Entries) > 0
}

// readOlder reads the page above as the person comes near the top of what the
// app has.
func (a *App) readOlder(t *talk) {
	ui.Watch(func() string {
		a.on()
		if t.busy || t.failed != "" || t.conv.Older() == "" || !a.isUp(t.r.Machine) || !a.onTop(t.r) {
			return ""
		}
		first, last := t.list.Visible()
		if t.marks.older || last > first && first <= talkNearTop {
			return t.conv.Older()
		}
		return ""
	}, func(at, _ string) {
		if at != "" && !t.busy {
			a.readTalk(t, "", at)
		}
	})
}

// whyNoTalk says why a conversation cannot show and what to do, or nil for a
// fault that goes away by itself.
func whyNoTalk(r Route, err error) *whyNot {
	if g := appui.MissingGrant(err); len(g.Missing) > 0 {
		return missingGrant(r.Machine, r.Machine+" does not let this device read conversations.", g)
	}
	if errors.Is(err, dc.ErrNotPerson) {
		return notPerson(r.Machine)
	}
	switch dc.VerbErrCode(err) {
	case "not_human":
		return notPerson(r.Machine)
	case "no_transcript":
		w := &whyNot{
			title: r.Title + " has no conversation to show yet.",
			body:  "It shows here after the agent takes a prompt.",
			wait:  true,
		}
		if r.Harness != "" {
			w.body += " If it does not, run this on " + r.Machine + ". Then start the agent again."
			w.setting = []string{"tuios integration install " + r.Harness}
		}
		return w
	case "unsupported_harness":
		name := harnessName(r.Harness)
		if name == "" {
			name = "this agent's"
		}
		return &whyNot{title: "tuios cannot read " + name + " conversations.", body: "Open the terminal to see what the agent does."}
	case dc.ErrVerbUnknownVerb:
		return &whyNot{title: r.Machine + " runs an older tuios.", body: "Update tuios on " + r.Machine + " to read conversations here."}
	case "window_not_found", "session_not_found":
		return &whyNot{title: r.Title + " is closed.", body: "Its terminal is not on " + r.Machine + " now.", wait: true}
	case "forbidden":
		w := &whyNot{title: r.Machine + " refused to show this conversation.", grant: true}
		if ve, ok := errors.AsType[*dc.VerbCallError](err); ok && ve.Hint != nil {
			w.body = ve.Hint.Detail
		}
		return w
	}
	return nil
}

func notPerson(machine string) *whyNot {
	return &whyNot{
		title: machine + " shows conversations only to you, and it cannot tell that this device is yours.",
		body:  "Update tuios on " + machine + " and start its daemon again. Then try again here.",
		grant: true,
	}
}

// steers reports whether Escape stops the work of the agent, and nothing else.
func steers(ag *dc.Agent) bool {
	return ag != nil && slices.Contains([]string{"claude", "codex", "gemini"}, harnessName(ag.Harness))
}

// stops reports whether r has work that Stop can end, and since when.
func (a *App) stops(r Route) (since int64, ok bool) {
	row := a.rowAt(r)
	if row.Agent == nil || row.Agent.State != dc.AgentWorking || row.Item != nil && appui.NeedsItem(row.Item) {
		return 0, false
	}
	return row.Agent.StateAt, true
}

// stopping reports whether the work of r got its Stop.
func (a *App) stopping(r Route) bool {
	since, ok := a.stopped[stopAt(r)]
	now, works := a.stops(r)
	return ok && works && since == now
}

func stopAt(r Route) [3]string { return [3]string{r.Machine, r.Session, r.Window} }

// stopWait is how long the app waits for the work to end before it offers Stop
// again.
const stopWait = 10 * time.Second

// stopWork stops the work of an agent. Each Stop of the app comes here. It ends
// only the work that the person saw.
func (a *App) stopWork(r Route) {
	if !a.may(r.Machine, "write") || a.stopping(r) {
		return
	}
	since, ok := a.stops(r)
	if !ok {
		if a.asksNow(r) {
			a.sayAsks("Not stopped. ", r)
		}
		return
	}
	at := stopAt(r)
	a.change(func() {
		if a.stopped == nil {
			a.stopped = map[[3]string]int64{}
		}
		a.stopped[at] = since
	})
	a.after(stopWait, func() {
		if now, works := a.stops(r); !works || now != since || a.stopped[at] != since {
			return
		}
		a.change(func() { delete(a.stopped, at) })
		a.say(a.nameAt(r)+" still works. Press Stop again, or open its terminal.", nil)
	})
	a.keyUnlessAsked(r, "Escape", "Not stopped", func() bool {
		now, works := a.stops(r)
		if works && now != since {
			a.say("Not stopped. "+a.nameAt(r)+" started other work.", nil)
		}
		return works && now == since
	}, func() { delete(a.stopped, at) })
}

// nextMode changes the mode of an agent. On a question about a change of a file
// the same key can allow all changes.
func (a *App) nextMode(r Route) {
	if a.may(r.Machine, "write") {
		a.keyUnlessAsked(r, "BTab", "Mode not changed", func() bool { return true }, func() {})
	}
}

func (a *App) asksNow(r Route) bool {
	it := a.rowAt(r).Item
	return it != nil && appui.NeedsItem(it)
}

func (a *App) sayAsks(what string, r Route) {
	a.say(what+a.nameAt(r)+" asks you something. Answer it first.", nil)
}

// keyUnlessAsked sends a key that answers a question when one is open, so it
// sends the key only without a question. It asks the machine, looks once more at
// what the app knows, and tells the machine to refuse the key when a question or
// another agent is there as it types. An older machine does not know the last
// part. still reports whether the key has its use yet, and undo runs when the
// key did not go.
func (a *App) keyUnlessAsked(r Route, key, not string, still func() bool, undo func()) {
	saw, name := a.sawAgent(r), a.nameAt(r)
	failed := func(err error) {
		switch {
		case isAsked(err):
			a.later(func() { undo(); a.sayAsks(not+". ", r) })
			return
		case isOther(err):
			a.later(func() { undo(); a.say(not+". "+agentGone(name), nil) })
			return
		}
		a.later(undo)
		a.fail(r.Machine, not, err)
	}
	go func() {
		p, err := a.B.Prompt(r.Machine, r.Session, r.Window)
		if err != nil {
			failed(err)
			return
		}
		a.later(func() {
			switch {
			case saw.Other(a.sawAgent(r)):
				failed(errOther(name))
				return
			case p.Found || a.asksNow(r):
				undo()
				a.sayAsks(not+". ", r)
				return
			case !still():
				undo()
				return
			}
			x := saw
			x.NoQuestion = true
			go func() {
				if _, err := a.B.Do(r.Machine, "send-keys", x.On(map[string]any{"session": r.Session, "window": r.Window, "keys": key})); err != nil {
					failed(err)
				}
			}()
		})
	}()
}
