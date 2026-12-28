package phone

import (
	"cmp"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// tasks is the task board of every machine. The main thread alone uses it. A
// view reads the signals, and the other fields after App.on.
type tasks struct {
	// shown counts the pages that show the board. The cards are read only for
	// them.
	shown int
	by    map[string]*machineTasks
	// moved holds where a card goes while its machine is asked, by its key.
	moved map[string]appui.Column

	// col is the column that a phone shows. The board chooses it, as auto, until
	// every machine gave its cards or the person picked one.
	col    *ui.Signal[int]
	auto   int
	picked bool
	filter *ui.Signal[taskFilter]
	held   *ui.Signal[string]
	over   *ui.Signal[int]
	all    *ui.Signal[bool]
	sheet  *ui.Signal[bool]
	card   *ui.Signal[string]
	adding *ui.Signal[bool]
	text   *ui.Signal[string]
	addTo  Target
	// words are the whole texts of cards, by their key.
	words map[string]string
	// saving are new cards that their machine did not take yet.
	saving []appui.Card
	saved  int
}

// machineTasks are the cards of a machine, as it gave them at mark.
type machineTasks struct {
	mark          uint64
	read, loading bool
	// got is set once the machine gave its cards.
	got   bool
	cards []appui.Card
	why   string
	// failed counts the failed reads since the last good one, and again is when
	// to read after one.
	failed int
	again  time.Time
	// link is the connection of the last read.
	link int
}

// taskFilter keeps the cards of a project, or of the agents of a lead.
type taskFilter struct{ Project, Lead string }

// tasksAgain is the first wait after a failed read. Each further one doubles.
const tasksAgain = 5 * time.Second

// savingID begins the id of a card that its machine did not take yet.
const savingID = "saving-"

func newTasks() tasks {
	return tasks{by: map[string]*machineTasks{}, moved: map[string]appui.Column{}, words: map[string]string{},
		col: ui.NewSignal(int(appui.ColToDo)), filter: ui.NewSignal(taskFilter{}), held: ui.NewSignal(""), over: ui.NewSignal(-1), all: ui.NewSignal(false),
		sheet: ui.NewSignal(false), card: ui.NewSignal(""), adding: ui.NewSignal(false), text: ui.NewSignal("")}
}

// freshTasks has the next look read again where the last read failed.
func (a *App) freshTasks() {
	for _, t := range a.tasks.by {
		t.again, t.failed = time.Time{}, 0
	}
}

// readTasks reads the cards of each machine that changed since the last time,
// while a page shows them.
func (a *App) readTasks() {
	if a.tasks.shown == 0 {
		return
	}
	for _, m := range a.snap.Machines {
		t := a.tasks.by[m.Name]
		if t == nil {
			t = &machineTasks{}
			a.tasks.by[m.Name] = t
		}
		if mark := m.State.TasksMark(); m.Up() && !t.loading && (!t.read || t.mark != mark || t.why != "" && (t.link != a.linkNo(m.Name) || !a.now().Before(t.again))) {
			t.loading, t.read, t.mark = true, true, mark
			fetch(a, m.Name, func() ([]appui.Card, error) { return appui.ReadCards(m.Name, a.caller(m.Name)) }, func(cards []appui.Card, err error) {
				t.link = a.linkNo(m.Name)
				a.tookTasks(m.Name, cards, err)
			})
		}
	}
}

func (a *App) tookTasks(machine string, cards []appui.Card, err error) {
	t := a.tasks.by[machine]
	t.loading = false
	if t.why = ""; err != nil {
		t.why = refusedWords(machine, "list", err)
		wait := min(tasksAgain<<t.failed, time.Minute)
		t.failed = min(t.failed+1, 8)
		t.again = a.now().Add(wait)
		if a.after != nil && a.tasks.shown > 0 {
			a.after(wait, a.redraw)
		}
		return
	}
	t.cards, t.got, t.failed = cards, true, 0
	if !a.tasks.picked && a.tasks.held.Peek() == "" {
		a.tasks.auto = int(a.board().First())
		a.tasks.col.Set(a.tasks.auto)
		a.tasks.picked = a.tasksRead()
	}
}

// cards are the cards of every machine, with what their agents do now.
func (a *App) taskCards() []appui.Card {
	var out []appui.Card
	for _, m := range a.snap.Machines {
		t := a.tasks.by[m.Name]
		if t == nil {
			continue
		}
		for _, c := range t.cards {
			if session, window, ok := c.Pane(); ok {
				if ag := agentIn(m.State, session, window); ag != nil {
					h := *c.Holder
					h.State, h.Name, h.Harness = ag.State, cmp.Or(ag.Name, h.Name), cmp.Or(ag.Harness, h.Harness)
					c.Holder = &h
				}
			}
			out = append(out, c)
		}
	}
	return append(out, a.tasks.saving...)
}

func agentIn(st appui.State, session, window string) *dc.Agent {
	for i := range st.Agents {
		if ag := &st.Agents[i]; ag.Host == "" && ag.Session == session && ag.Window == window {
			return ag
		}
	}
	return nil
}

func (a *App) board() appui.Board { return appui.BoardOf(a.taskCards()) }

func (a *App) cardOf(key string) (appui.Card, bool) {
	for _, c := range a.taskCards() {
		if c.Key() == key {
			return c, true
		}
	}
	return appui.Card{}, false
}

// projectOf is the name of the project of a card.
func projectOf(c appui.Card) string {
	if c.Project == "" {
		return c.Session
	}
	return strings.TrimSuffix(path.Base(strings.ReplaceAll(c.Project, ":", "/")), ".git")
}

// cardWork is the button of a card.
type cardWork int

const (
	workNone cardWork = iota
	workStart
	workAnswer
	workChanges
)

func (w cardWork) String() string {
	return [...]string{"", "Start an agent", "Answer", "Look at the changes"}[w]
}

// cardView is a card as it shows. It holds values only, so a card stays as it
// is while nothing in it changed.
type cardView struct {
	key, title, where string
	col               appui.Column
	agent, harness    string
	lamp              lamp
	since             int64
	timer             bool
	words             string
	work              cardWork
	to                Route
	moving            bool
	// saving is set while its machine did not take the new card yet.
	saving bool
	// locked is set when this device may not change the card.
	locked bool
}

func (a *App) cardViewOf(c appui.Card, many bool) cardView {
	v := cardView{key: c.Key(), title: c.Title, where: projectOf(c), col: c.Column(), words: c.Status(), locked: a.cardsLocked(c.Machine),
		saving: strings.HasPrefix(c.ID, savingID)}
	if many {
		v.where = meta(v.where, c.Machine)
	}
	if to, ok := a.tasks.moved[v.key]; ok {
		v.col, v.moving = to, true
	}
	if c.Holder != nil {
		v.agent, v.harness = cmp.Or(c.Holder.Name, c.Holder.Harness, "An agent"), c.Holder.Harness
		v.words = ""
	}
	if session, window, ok := c.Pane(); ok {
		if m := a.machineOf(c.Machine); m != nil {
			if ag := agentIn(m.State, session, window); ag != nil {
				r := Row{Machine: c.Machine, Agent: ag, State: ag.State, Since: ag.StateAt}
				for i := range m.State.Items {
					if it := &m.State.Items[i]; it.Host == "" && it.Session == session && it.Window == window && it.SnoozedUntil == 0 {
						r.Item = it
						break
					}
				}
				e := entryOf(r)
				v.lamp, v.since, v.timer, v.to = e.lamp, e.since, e.timer, e.to
				v.words = e.words
			}
		}
	}
	if c.Holder != nil && v.to == (Route{}) {
		v.words = "No news from this agent"
		if c.Holder.Host != "" {
			v.words = "Works on " + c.Holder.Host
		}
	}
	switch v.col {
	case appui.ColDone:
		v.words, v.since, v.timer, v.work = "Finished "+dayWords(a.now(), c.StageAt), 0, false, workNone
		return v
	case appui.ColReview:
		if v.to != (Route{}) {
			v.work = workChanges
		}
	case appui.ColNeedsYou:
		if v.to != (Route{}) {
			v.work = workAnswer
		} else if c.Holder == nil {
			v.work = workStart
		}
	case appui.ColToDo:
		if c.Holder == nil {
			v.work = workStart
		}
	}
	if c.Blocked != nil && strings.TrimSpace(c.Blocked.Reason) != "" {
		v.words = strings.TrimSpace(c.Blocked.Reason)
	}
	if v.saving {
		v.words = "Saving"
	}
	if v.moving {
		v.work = workNone
		if v.words == "" && v.col == appui.ColWorking {
			v.words = "Starting an agent"
		}
	}
	return v
}

// dayWords is a time as people say it: "at 14:20", "yesterday", "on Monday",
// "on 2 January".
func dayWords(now time.Time, at int64) string {
	t := time.Unix(0, at).In(now.Location())
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	switch days := int(day(now).Sub(day(t)).Hours() / 24); {
	case days <= 0:
		return "at " + t.Format("15:04")
	case days == 1:
		return "yesterday"
	case days < 7:
		return "on " + t.Format("Monday")
	}
	return "on " + t.Format("2 January")
}

// teams are the leads with their agents, on every machine.
func (a *App) teams() []appui.Team {
	names := make([]string, len(a.snap.Machines))
	for i, m := range a.snap.Machines {
		names[i] = m.Name
	}
	return appui.TeamsOf(names, func(name string) appui.State { return a.machineOf(name).State })
}

func paneKey(machine, session, window string) string {
	return Route{Machine: machine, Session: session, Window: window}.key()
}

// boardView are the cards in their columns, under the filter.
type boardView [appui.Columns][]cardView

func (a *App) boardNow() boardView {
	a.on()
	f := a.tasks.filter.Get()
	var team map[string]bool
	if f.Lead != "" {
		team = map[string]bool{f.Lead: true}
		for _, t := range a.teams() {
			if paneKey(t.Lead.Machine, t.Lead.Agent.Session, t.Lead.Agent.Window) == f.Lead {
				for _, m := range t.Members {
					team[paneKey(m.Machine, m.Agent.Session, m.Agent.Window)] = true
				}
			}
		}
	}
	many := len(a.snap.Machines) > 1
	var out boardView
	for _, list := range a.board() {
		for _, c := range list {
			if f.Project != "" && projectOf(c) != f.Project {
				continue
			}
			if session, window, ok := c.Pane(); team != nil && (!ok || !team[paneKey(c.Machine, session, window)]) {
				continue
			}
			v := a.cardViewOf(c, many)
			out[v.col] = append(out[v.col], v)
		}
	}
	return out
}

// moveCard puts a card in another column, or says why it cannot go there.
func (a *App) moveCard(key string, to appui.Column) {
	c, ok := a.cardOf(key)
	if _, busy := a.tasks.moved[key]; !ok || busy {
		return
	}
	m := c.MoveTo(to)
	switch {
	case m.Why != "":
		a.say(m.Why, nil)
		return
	case m.Start:
		a.startCard(c)
		return
	case len(m.Do) == 0 || !a.may(c.Machine, "write"):
		return
	}
	a.change(func() { a.tasks.moved[key] = to })
	t := a.target(Route{Machine: c.Machine, Session: c.Session})
	go func() {
		moved, err := a.onCard(t, &c, m.Do)
		if err != nil {
			a.fail(c.Machine, "Not done", err)
		}
		a.reread(c.Machine, key)
		if err != nil {
			return
		}
		if moved == nil {
			a.Toast("Moved to " + to.String())
			return
		}
		a.offer("Moved to "+to.String(), func() error {
			_, err := a.onCard(t, moved, m.Undo)
			a.reread(c.Machine, "")
			if errors.Is(err, errCard) {
				return undone("The card changed. Undo skipped it.")
			}
			return err
		})
	}()
}

// reread reads the cards of a machine now. The card key is then where the
// machine has it. Call it on a goroutine.
func (a *App) reread(machine, key string) {
	cards, err := appui.ReadCards(machine, a.caller(machine))
	a.later(func() {
		a.settled(key)
		if a.tasks.by[machine] == nil {
			a.tasks.by[machine] = &machineTasks{read: true}
		}
		if err == nil {
			t := a.tasks.by[machine]
			t.cards, t.got, t.why, t.failed = cards, true, "", 0
		}
	})
}

// settled ends the wait for a card.
func (a *App) settled(key string) {
	delete(a.tasks.moved, key)
	a.tasks.saving = slices.DeleteFunc(a.tasks.saving, func(c appui.Card) bool { return c.Key() == key })
}

// cardsLocked reports whether this device may not change the cards of a
// machine.
func (a *App) cardsLocked(machine string) bool {
	return len(a.lastGrantOf(machine, "write").Missing) > 0
}

// startCard starts an agent on a card with the choices of the last start on its
// machine. Before the first start, and when these choices do not work, the
// person makes them in New.
func (a *App) startCard(c appui.Card) {
	f := a.form
	last, known := f.kept.By[c.Machine]
	m := a.machineOf(c.Machine)
	dir := a.folderOf(c.Machine, c.Session, "")
	if !known || dir == "" || m == nil {
		a.newFor(c)
		return
	}
	if missing := m.Rights.Missing("open", "write"); len(missing) > 0 {
		a.offerAccess(c.Machine, appui.Grant{Missing: missing, Table: m.Rights.Table})
		return
	}
	turn := a.beginNavigation()
	key, st, begun := c.Key(), m.State, a.now()
	a.change(func() { a.tasks.moved[key] = appui.ColWorking })
	go func() {
		choices, err := appui.ReadStartChoices(a.caller(c.Machine), st)
		n := appui.NewAgent{Text: a.cardText(c), Folder: dir, Worktree: last.Copy && c.Project != "", Card: &c}
		n = choices.Defaults(n, appui.NewAgent{Harness: last.Harness})
		if err != nil || choices.Problem(c.Machine, n) != "" || choices.Warning(n) != "" {
			a.later(func() {
				delete(a.tasks.moved, key)
				if turn == a.navSeq.Load() {
					a.newFor(c)
				}
			})
			return
		}
		got, err := choices.Start(a.caller(c.Machine), st, n)
		if err != nil {
			a.fail(c.Machine, "Not started", err)
			a.reread(c.Machine, key)
			return
		}
		g, _ := choices.Agent(n.Harness)
		a.later(func() {
			log := &startLog{place: place{c.Machine, dir}, started: got, daemon: st.Daemon, agent: g.Label(), message: n.Text, begun: begun, ran: a.now(), aside: true}
			a.started(log, n, nil)
		})
		a.reread(c.Machine, key)
	}()
}

// cardText is what the agent of a card is to do. Call it on a goroutine.
func (a *App) cardText(c appui.Card) string {
	var out struct {
		Prompt string `json:"prompt"`
	}
	if a.B.Call(c.Machine, "get-task", map[string]any{"session": c.Session, "id": c.ID}, &out) == nil {
		return cmp.Or(strings.TrimSpace(out.Prompt), c.Title)
	}
	return c.Title
}

// startWords say what a touch on Start does for a card, or "" when New asks
// first.
func (a *App) startWords(c appui.Card) string {
	last, known := a.form.kept.By[c.Machine]
	dir := a.folderOf(c.Machine, c.Session, "")
	if !known || dir == "" {
		return ""
	}
	who := programName(cmp.Or(c.Harness, last.Harness))
	where := path.Base(dir) + " on " + c.Machine
	if last.Copy && c.Project != "" {
		return who + ", in a copy of " + where
	}
	return who + ", in " + where
}

func (a *App) openCard(key string) {
	a.tasks.card.Set(key)
	a.tasks.sheet.Set(true)
	c, ok := a.cardOf(key)
	if !ok {
		return
	}
	go func() {
		text := a.cardText(c)
		a.later(func() { a.tasks.words[key] = text })
	}()
}

func (a *App) deleteCard(c appui.Card) {
	a.tasks.sheet.Set(false)
	if !a.may(c.Machine, "write") {
		return
	}
	t := a.target(Route{Machine: c.Machine, Session: c.Session})
	go func() {
		text := a.cardText(c)
		if _, err := a.onCard(t, &c, []appui.VerbCall{{Verb: "remove-task", Params: map[string]any{"session": c.Session, "id": c.ID}}}); err != nil {
			a.fail(c.Machine, "Not deleted", err)
			return
		}
		a.reread(c.Machine, "")
		a.offer("Deleted "+c.Title, func() error {
			p := map[string]any{"session": c.Session, "title": c.Title, "stage": c.Stage}
			if text != c.Title {
				p["prompt"] = text
			}
			if c.Project != "" {
				p["project"] = c.Project
			}
			_, err := a.onCard(t, nil, []appui.VerbCall{{Verb: "add-task", Params: p}})
			a.reread(c.Machine, "")
			return err
		})
	}()
}

// sessionPlaces are the sessions that can get a new card. The one of the filter
// is first, and the ones that this device may not change are last.
func (a *App) sessionPlaces() []Target {
	want := a.tasks.filter.Get().Project
	var out []Target
	for _, m := range a.snap.Machines {
		if !m.Up() || !m.State.Fresh() {
			continue
		}
		for _, ss := range m.State.Sessions {
			out = append(out, Target{Machine: m.Name, Daemon: m.State.Daemon, Session: ss.Name, SessionID: ss.ID})
		}
	}
	slices.SortStableFunc(out, func(x, y Target) int {
		first := func(p Target) int {
			switch {
			case a.cardsLocked(p.Machine):
				return 2
			case p.Session == want:
				return 0
			}
			return 1
		}
		return first(x) - first(y)
	})
	return out
}

// canAdd reports whether the project of the new card is there.
func (a *App) canAdd() bool {
	a.on()
	_, ok := a.cardGoesTo()
	return ok
}

func (a *App) cardGoesTo() (Target, bool) {
	all := a.sessionPlaces()
	i := slices.IndexFunc(all, a.tasks.addTo.sameRun)
	if i < 0 || a.cardsLocked(all[i].Machine) {
		return Target{}, false
	}
	return all[i], true
}

func (a *App) noPlaceWhy() string {
	a.on()
	t := a.tasks.addTo
	if t == (Target{}) {
		return ""
	}
	_, err := a.check(t)
	switch {
	case errors.Is(err, dc.ErrOtherDaemon):
		return refusedWords(t.Machine, "write", err) + " Choose the project again."
	case err != nil:
		return t.Session + ": " + err.Error()
	}
	return ""
}

func (a *App) addCard() {
	t := &a.tasks
	text := t.text.Peek()
	to, ok := a.cardGoesTo()
	if strings.TrimSpace(text) == "" || !ok || !a.may(to.Machine, "write") {
		return
	}
	step := appui.AddCard(to.Session, text)
	title, _ := step.Params["title"].(string)
	t.saved++
	c := appui.Card{Machine: to.Machine, Task: dc.Task{ID: savingID + strconv.Itoa(t.saved), Session: to.Session, Title: title, Stage: dc.StageTodo, StageAt: a.now().UnixNano()}}
	a.change(func() {
		t.saving = append(t.saving, c)
		t.moved[c.Key()] = appui.ColToDo
	})
	t.adding.Set(false)
	t.text.Set("")
	go func() {
		if _, err := a.onCard(to, nil, []appui.VerbCall{step}); err != nil {
			a.fail(to.Machine, "Not added", err)
			a.later(func() {
				a.settled(c.Key())
				if t.text.Peek() == "" {
					t.text.Set(text)
				}
			})
			return
		}
		a.reread(to.Machine, c.Key())
	}()
}
