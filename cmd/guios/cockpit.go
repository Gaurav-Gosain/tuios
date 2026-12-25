package main

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/integration"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	ckNeeds = iota
	ckReview
	ckWorking
	ckIdle
	ckSettled
	ckSnoozed
	ckGroups
)

const ckHold = 400 * time.Millisecond

const ckSettleAfter = time.Hour

const ckFoldAt = 8

const ckNewFlash = 400 * time.Millisecond

const ckRiskWindow = 3 * time.Second

type ckRowKind uint8

const (
	ckRowHead ckRowKind = iota
	ckRowAgent
	ckRowItem
	ckRowMore
	ckRowBand
)

type ckRow struct {
	kind   ckRowKind
	group  int
	count  int
	agent  int
	item   *daemonclient.AttentionItem
	key    string
	folded bool
	title  string
}

type ckPlaced struct {
	shown, want int
	since       time.Time
	st          proto.Status
	unread      bool
}

type ckShown struct {
	key   string
	since time.Time
}

type ckArmed struct {
	decision, item string
	at             time.Time
}

type cockpit struct {
	cardShown           bool
	open                bool
	edit                *ckEdit
	editScroll          ui.ScrollState
	cardView            ui.Rect
	focusRect, replyBox ui.Rect
	tabH, tabY          float32
	cardKeep            float32
	tabMin, cardH       float32
	gapH                float32
	editBoxW            float32
	manyHarness         bool
	keptEdits           map[string]*integration.EditBody
	editLast            [2]ui.Rect
	view                int
	jumpTo              *ckJump
	focusView           bool
	zoomed              string
	advance             string
	advanceAt           time.Time
	fleetRect, cardRect ui.Rect
	lightbox            *ckThreadImage
	artSeen             map[string]bool

	agents          []client.Agent
	letters         map[string]string
	items           []daemonclient.AttentionItem
	loaded          bool
	err             string
	fetching, again bool

	rows                []ckRow
	sel                 string
	selAgt              string
	placed              map[string]ckPlaced
	agentsAt            time.Time
	pushed              map[string]ckPushed
	pushedAt            time.Time
	folded              map[int]bool
	opened              map[int]bool
	needsOnly           bool
	workingOnly         bool
	groupN              [ckGroups]int
	kind                string
	groupBy             string
	marks               map[string]bool
	recap               ckRecapView
	tab                 string
	picked              string
	chosen              map[string]string
	stacked, stackFocus bool
	narrow              bool
	head                ckHeadFit
	fleetW, focusW      float32

	shown             ckShown
	cardKey           string
	promptToasts      map[string]string
	wasHeld           map[string]bool
	peek              *ckPeek
	armed             ckArmed
	question          *ckQuestion
	confirmed         bool
	answered          map[string]ckAnsweredItem
	placedFree        map[string]bool
	nothingAt         time.Time
	nothingQuestion   bool
	nothingOff        bool
	reason, reasonFor string
	undo              *ckUndo

	fleetFocus ui.Handle

	threads map[string]*ckThread
	reply   ckReply
	tabs    ckTabs

	spawn, spawnDraft *spawnSheet
	spawnGen          uint64
	spawnLast         string
	spawnUI           spawnHandles
	selectWhenSeen    string
	selectName        string
	spawnTasks        map[string]string
	cmp               *ckCompare
	newHover          bool
}

type ckUndo struct {
	agent client.Agent
	id    string
	until time.Time
}

func (a *App) cockpitClient() *client.Client {
	if h := a.local(); h != nil && h.conn == connReady {
		return h.cl
	}
	return nil
}

func (a *App) toggleCockpit() {
	if a.ck.open {
		a.closeCockpit()
		return
	}
	a.ck.open = true
	a.moveKeys("view")
	a.reportView()
	a.refreshCockpit()
	if sid, pane, ok := strings.Cut(a.ck.zoomed, "\x00"); ok {
		a.ck.zoomed = ""
		if s := a.session(sid); s != nil && s.Zoomed == pane {
			a.zoomPane(s, pane)
		}
	}
}

func (a *App) closeCockpit() {
	a.ck.open = false
	a.ck.reason = ""
	a.moveKeys("view")
	a.reportView()
}

func (a *App) cockpitEvent(ev *proto.DaemonEvent) {
	if ev == nil {
		return
	}
	if !a.ck.open {
		switch ev.Type {
		case "agent-state", "attention", "agent-message", "window-closed", "window-created", "agent-seen", "agent-meta":
			a.refreshCockpit()
		}
		return
	}
	switch ev.Type {
	case "fan-verdict":
		a.compareEvent(ev.Session)
		return
	case "agent-state":
		a.compareEvent(ev.Session)
	}
	switch ev.Type {
	case "transcript":
		if ag, ok := a.ckSelectedAgent(); ok && ag.Window == ev.Window {
			a.fetchThread(ag, false)
		}
		return
	case "agent-message":
		a.ckMailChanged(ev)
	case "task-claimed", "task-finished", "task-changed":
		a.ckTasksChanged()
		return
	case "agent-activity":
		return
	case "agent-state":
		if ag, ok := a.ckSelectedAgent(); ok && ag.Window == ev.Window {
			a.fetchQueued(ag)
			if th := a.ck.threads[threadKey(ag)]; th != nil && th.err != "" {
				a.fetchThread(ag, true)
			}
		}
	}
	a.refreshCockpit()
}

func (a *App) refreshCockpit() {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	if a.ck.fetching {
		a.ck.again = true
		return
	}
	a.ck.fetching = true
	began := time.Now()
	go func() {
		agents, items, err := cl.Agents()
		a.update(func() {
			a.ck.fetching = false
			if err != nil {
				a.ck.err = err.Error()
			} else {
				a.ck.err = ""
				a.ck.setAgents(agents)
				a.ck.items, a.ck.loaded = items, true
				a.ck.agentsAt = time.Now()
				if at := cl.HumanInputAt(); !at.IsZero() {
					a.notes.quietUntil = at.Add(time.Duration(a.notifyCfg.QuietActive()) * time.Second)
				}
				a.syncNotes()
				a.syncPluginDialogs()
				a.runPendingActions()
				a.ck.ckRefetched(began)
				a.shareAgentStates()
				a.ckKeepAnswered()
				a.ck.letters = ckFanLetters(agents)
				if a.ck.undo != nil && time.Now().After(a.ck.undo.until) {
					a.ck.undo = nil
				}
			}
			if a.ck.again {
				a.ck.again = false
				a.refreshCockpit()
			}
		})
	}()
}

func ckShownGroup(ag client.Agent, it *daemonclient.AttentionItem, now time.Time) int {
	st, unread := ckStatus(ag, it)
	g := ckIdle
	switch {
	case st == proto.Waiting || st == proto.Failed:
		g = ckNeeds
	case st == proto.Working:
		g = ckWorking
	case unread:
		g = ckReview
	case ag.StateAt > 0 && now.Sub(time.Unix(0, ag.StateAt)) > ckSettleAfter:
		g = ckSettled
	}
	if ag.Settled && g != ckNeeds {
		g = ckSettled
	}
	return g
}

func (a *App) ckItemOf(ag client.Agent) *daemonclient.AttentionItem {
	if ag.Host != "" {
		return nil
	}
	for i := range a.ck.items {
		it := &a.ck.items[i]
		if it.Kind != daemonclient.AttentionOutbox && it.Host == "" && it.Session == ag.Session && it.Window == ag.Window {
			return it
		}
	}
	return nil
}

func (a *App) ckHoldGroup(c *ui.Context, key string, want int, st proto.Status, unread bool, now time.Time) int {
	ck := &a.ck
	if ck.placed == nil {
		ck.placed = map[string]ckPlaced{}
	}
	p, ok := ck.placed[key]
	switch {
	case !ok:
		p = ckPlaced{shown: want, want: want, since: now}
	case p.want != want:
		p.want, p.since = want, ck.moveSince(p, want, now)
	}
	if p.shown == ckNeeds && p.want != ckNeeds && ck.placedFree[key] {
		p.shown = p.want
	}
	if p.shown != p.want && p.want == ckNeeds {
		p.shown = ckNeeds
	}
	if p.shown != p.want {
		if due := p.since.Add(ckHold); now.Before(due) {
			c.After(due.Sub(now))
		} else {
			p.shown = p.want
		}
	}
	if p.shown != ckNeeds {
		delete(ck.placedFree, key)
	}
	if p.shown == p.want {
		p.st, p.unread = st, unread
	}
	ck.placed[key] = p
	return p.shown
}

func (ck *cockpit) moveSince(p ckPlaced, want int, now time.Time) time.Time {
	if p.want == want {
		return p.since
	}
	if at := ck.agentsAt; at.After(p.since) && at.Before(now) {
		return at
	}
	return now
}

func ckSilent(ag client.Agent) bool { return ag.State == "unknown" && ag.Reason == "silent" }

func ckSilentFor(ag client.Agent, now time.Time) string {
	return workedFor(now.Sub(time.Unix(0, ag.StateAt)).Milliseconds())
}

func (a *App) ckShownStatus(ag client.Agent, it *daemonclient.AttentionItem) (proto.Status, bool) {
	p, ok := a.ck.placed[ag.Key()]
	if !ok || p.st == "" || !a.ck.open {
		return ckStatus(ag, it)
	}
	now := time.Now()
	want := ckShownGroup(ag, it, now)
	if p.shown == ckNeeds && want != ckNeeds && a.ck.placedFree[ag.Key()] {
		return ckStatus(ag, it)
	}
	if (p.shown != p.want || want != p.want && want != ckNeeds) && now.Before(a.ck.moveSince(p, want, now).Add(ckHold)) {
		return p.st, p.unread
	}
	return ckStatus(ag, it)
}

func (a *App) buildCockpitRows(c *ui.Context) []ckRow {
	ck := &a.ck
	now := c.Now()
	var groups [ckGroups][]ckRow
	byKey := make(map[string]int, len(ck.agents))
	for i, ag := range ck.agents {
		byKey[ag.Session+"\x00"+ag.Window] = i
	}
	used := map[int]bool{}
	needing := ck.needAgents()
	for i := range ck.items {
		it := &ck.items[i]
		g := ckNeeds
		switch {
		case it.SnoozedUntil != 0:
			g = ckSnoozed
		case it.WithParentUntil != 0:
			g = ckWorking
		case it.Kind == daemonclient.AttentionFinished, it.Kind == daemonclient.AttentionNotice:
			g = ckReview
		case it.Kind == daemonclient.AttentionOutbox:
			continue
		}
		idx := -1
		if it.Window != "" && it.Host == "" {
			if j, ok := byKey[it.Session+"\x00"+it.Window]; ok {
				idx = j
			}
		}
		if g == ckReview && idx >= 0 && needing[idx] {
			continue
		}
		if g == ckReview && idx >= 0 && it.Kind != daemonclient.AttentionNotice {
			if st, unread := ckStatus(ck.agents[idx], it); !unread || st != proto.Idle {
				continue
			}
		}
		if idx >= 0 && used[idx] {
			continue
		}
		kind := ckRowItem
		key := "i:" + it.ID
		if idx >= 0 {
			used[idx] = true
			kind = ckRowAgent
			st, unread := ckStatus(ck.agents[idx], it)
			g = a.ckHoldGroup(c, ck.agents[idx].Key(), g, st, unread, now)
		}
		groups[g] = append(groups[g], ckRow{kind: kind, group: g, agent: idx, item: it, key: key})
	}
	for i, ag := range ck.agents {
		if used[i] {
			continue
		}
		st, unread := ckStatus(ag, nil)
		g := a.ckHoldGroup(c, ag.Key(), ckShownGroup(ag, nil, now), st, unread, now)
		groups[g] = append(groups[g], ckRow{kind: ckRowAgent, group: g, agent: i, key: "a:" + ag.Key()})
	}
	var rows []ckRow
	var bands []ckBand
	for g := range ckGroups {
		var items []ckRow
		for _, r := range groups[g] {
			if ck.kindAdmits(r) {
				items = append(items, r)
			}
		}
		ck.groupN[g] = len(items)
		if len(items) == 0 || ck.needsOnly && g != ckNeeds || ck.workingOnly && g != ckWorking {
			continue
		}
		if g == ckNeeds {
			rank := map[string]int{}
			for n, nd := range ck.needs() {
				switch {
				case nd.Agent >= 0:
					rank["a"+strconv.Itoa(nd.Agent)] = n
				case nd.Item != nil:
					rank["i"+nd.Item.ID] = n
				}
			}
			at := func(r ckRow) int {
				k := "a" + strconv.Itoa(r.agent)
				if r.agent < 0 && r.item != nil {
					k = "i" + r.item.ID
				}
				if n, ok := rank[k]; ok {
					return n
				}
				return len(rank)
			}
			sort.SliceStable(items, func(i, j int) bool { return at(items[i]) < at(items[j]) })
		}
		if g != ckNeeds && g != ckSnoozed {
			sort.SliceStable(items, func(i, j int) bool {
				ai, aj := ck.rowAgent(items[i]), ck.rowAgent(items[j])
				if ai.StateAt != aj.StateAt {
					return ai.StateAt < aj.StateAt
				}
				return ai.Name < aj.Name
			})
		}
		if ck.groupBy != ckGroupState && g != ckNeeds {
			bands = a.ckBandAdd(bands, ck.groupBy, items)
			continue
		}
		head := ckRow{kind: ckRowHead, group: g, agent: -1, count: len(items), key: "h:" + strconv.Itoa(g)}
		if ck.folded[g] {
			head.folded = true
			rows = append(rows, head)
			continue
		}
		rows = append(rows, head)
		for n, r := range items {
			if g != ckNeeds && n >= ckFoldAt && !ck.opened[g] {
				rows = append(rows, ckRow{kind: ckRowMore, group: g, agent: -1, count: len(items) - n, key: "m:" + strconv.Itoa(g)})
				break
			}
			rows = append(rows, r)
		}
	}
	for _, b := range bands {
		rows = append(rows, ckRow{kind: ckRowBand, agent: -1, count: len(b.rows), title: b.title, key: "b:" + b.key})
		rows = append(rows, b.rows...)
	}
	return rows
}

func (ck *cockpit) setAgents(agents []client.Agent) {
	at := make(map[string]int, len(agents))
	for i, ag := range agents {
		at[ag.Key()] = i
	}
	for i := range ck.rows {
		r := &ck.rows[i]
		if r.agent < 0 {
			continue
		}
		j, ok := -1, false
		if r.agent < len(ck.agents) {
			j, ok = at[ck.agents[r.agent].Key()]
		}
		if !ok {
			j = -1
		}
		r.agent = j
	}
	ck.agents = agents
}

func (ck *cockpit) rowAgent(r ckRow) client.Agent {
	if r.agent >= 0 && r.agent < len(ck.agents) {
		return ck.agents[r.agent]
	}
	return client.Agent{}
}

func (r ckRow) selectable() bool {
	return r.kind == ckRowAgent || r.kind == ckRowItem || r.kind == ckRowHead && r.folded
}

func (a *App) ckClamp() {
	ck := &a.ck
	if n := ck.selectName; n != "" {
		for _, r := range ck.rows {
			if r.agent >= 0 && ck.agents[r.agent].Name == n && ck.agents[r.agent].Host == "" {
				ck.selectName = ""
				a.ckSelect(r)
				return
			}
		}
	}
	if k := ck.selectWhenSeen; k != "" {
		for _, r := range ck.rows {
			if r.agent >= 0 && ck.agents[r.agent].Key() == k {
				ck.selectWhenSeen = ""
				a.ckSelect(r)
				return
			}
		}
	}
	if i := ck.index(ck.sel); i >= 0 {
		return
	}
	for _, r := range ck.rows {
		if r.agent >= 0 && ck.agents[r.agent].Key() == ck.selAgt && ck.selAgt != "" {
			ck.sel = r.key
			return
		}
	}
	for _, r := range ck.rows {
		if r.kind == ckRowAgent || r.kind == ckRowItem {
			a.ckSelect(r)
			return
		}
	}
	ck.sel, ck.selAgt = "", ""
}

func (ck *cockpit) index(key string) int {
	if key == "" {
		return -1
	}
	return slices.IndexFunc(ck.rows, func(r ckRow) bool { return r.key == key })
}

func (a *App) ckSelect(r ckRow) {
	ck := &a.ck
	if ck.sel == r.key {
		return
	}
	ck.sel = r.key
	ck.selAgt = ""
	ck.reason = ""
	ck.armed = ckArmed{}
	ck.question = nil
	if r.agent >= 0 {
		ag := ck.agents[r.agent]
		ck.selAgt = ag.Key()
		a.fetchThread(ag, true)
	}
	if t := a.ckTabFor(r); t != ck.tab {
		ck.tab = t
		a.ckTabOpened()
	}
}

func (a *App) ckMove(d int) {
	ck := &a.ck
	i := ck.index(ck.sel)
	for j := i + d; j >= 0 && j < len(ck.rows); j += d {
		if ck.rows[j].selectable() {
			a.ckSelect(ck.rows[j])
			return
		}
	}
}

func (a *App) ckSelected() (ckRow, bool) {
	ck := &a.ck
	if i := ck.index(ck.sel); i >= 0 {
		return ck.rows[i], true
	}
	return ckRow{}, false
}

func (a *App) ckOnAgent() bool {
	r, ok := a.ckSelected()
	return ok && r.kind != ckRowHead && r.kind != ckRowMore
}

func (a *App) ckSelectedAgent() (client.Agent, bool) {
	r, ok := a.ckSelected()
	if !ok || r.agent < 0 {
		return client.Agent{}, false
	}
	return a.ck.agents[r.agent], true
}

func (a *App) goToAgent(ag client.Agent) {
	s := a.localSession(ag.Session)
	if s == nil {
		a.toast(locales.CockpitNoPane())
		return
	}
	sid := s.ID
	if ag.Workspace > 0 && ag.Workspace != s.Workspace {
		a.call(sid, "workspace", proto.WorkspaceParams{Session: sid, Workspace: ag.Workspace}, nil)
	}
	if s.PaneByID(ag.Window) != nil {
		a.setFocus(s, ag.Window)
	} else {
		if a.focus == nil {
			a.focus = map[string]string{}
		}
		a.focus[sid] = ag.Window
	}
	a.wantFocus = ag.Window
	a.selectSession(sid)
	a.ck.open = false
	a.reportView()
	cols, rows := 0, 0
	if t := a.termFor(ag.Window); t != nil {
		cols, rows = t.Size()
	}
	if s.PaneByID(ag.Window) != nil && len(s.Panes) > 1 && s.Zoomed != ag.Window && cols > 0 && (cols < 80 || rows < 24) {
		a.zoomPane(s, ag.Window)
		a.ck.zoomed = sid + "\x00" + ag.Window
	}
	a.focusTerminal()
}

func (a *App) ckSettle() {
	ag, ok := a.ckSelectedAgent()
	cl := a.cockpitClient()
	if !ok || cl == nil {
		a.toast(locales.CockpitSettleOnlyAgent())
		return
	}
	action := "settle"
	if ag.Settled {
		action = "unsettle"
	}
	go func() {
		var out struct {
			ID string `json:"id"`
		}
		err := cl.VerbInto("mark-attention", map[string]any{"session": ag.Session, "window": ag.Window, "action": action}, true, &out)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			if action == "settle" {
				a.ck.undo = &ckUndo{agent: ag, id: out.ID, until: time.Now().Add(10 * time.Second)}
				a.toast(locales.CockpitSettled(ag.Name))
			}
			a.refreshCockpit()
		})
	}()
}

func (a *App) ckUndoSettle() {
	u := a.ck.undo
	cl := a.cockpitClient()
	if u == nil || time.Now().After(u.until) || cl == nil {
		a.toast(locales.CockpitNothingToUndo())
		return
	}
	a.ck.undo = nil
	go func() {
		p := map[string]any{"session": u.agent.Session, "window": u.agent.Window, "action": "unsettle"}
		if u.id != "" {
			p["id"] = u.id
		}
		_, err := cl.Verb("mark-attention", p, true)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
			}
			a.refreshCockpit()
		})
	}()
}

func (a *App) ckSnooze() {
	r, ok := a.ckSelected()
	cl := a.cockpitClient()
	if !ok || r.item == nil || cl == nil {
		a.toast(locales.CockpitSnoozeOnlyItem())
		return
	}
	it := *r.item
	action, p := "snooze", map[string]any{"id": it.ID}
	if it.SnoozedUntil != 0 {
		action = "wake"
	} else if it.Window != "" {
		p["until_change"] = true
	} else {
		p["for_ms"] = int64(time.Hour / time.Millisecond)
	}
	p["action"] = action
	go func() {
		_, err := cl.Verb("mark-attention", p, true)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
			}
			a.refreshCockpit()
		})
	}()
}

func (a *App) ckDismiss() {
	r, ok := a.ckSelected()
	cl := a.cockpitClient()
	if !ok || r.item == nil || cl == nil {
		return
	}
	id := r.item.ID
	go func() {
		_, err := cl.Verb("dismiss-attention", map[string]any{"id": id}, true)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
			}
			a.refreshCockpit()
		})
	}()
}

func (a *App) ckToggleFold(g int) {
	ck := &a.ck
	if ck.folded == nil {
		ck.folded = map[int]bool{}
	}
	ck.folded[g] = !ck.folded[g]
}

func (a *App) ckOpenMore(g int) {
	if a.ck.opened == nil {
		a.ck.opened = map[int]bool{}
	}
	a.ck.opened[g] = true
}

func ckStatus(ag client.Agent, it *daemonclient.AttentionItem) (proto.Status, bool) {
	switch {
	case it == nil:
	case it.WithParentUntil != 0:
		return proto.Working, false
	case it.Kind == daemonclient.AttentionNotice, it.Kind == daemonclient.AttentionFinished && (ag.State == "working" || ag.State == "needs_input"):
		it = nil
	}
	switch {
	case it != nil && it.Kind == daemonclient.AttentionFinished:
		return proto.Idle, true
	case it != nil && it.Kind == daemonclient.AttentionErrored:
		return proto.Failed, true
	case it != nil && it.Kind != daemonclient.AttentionMail && it.Kind != daemonclient.AttentionResume:
		return proto.Waiting, true
	}
	switch ag.State {
	case "working":
		return proto.Working, false
	case "needs_input":
		return proto.Waiting, true
	case "errored":
		return proto.Failed, true
	case "done":
		if ag.FinishedUnread {
			return proto.Idle, true
		}
		return statusDone, false
	}
	return proto.Idle, false
}

func (a *App) ckAdvanceAfter(ag client.Agent) {
	r, ok := a.ckSelected()
	if !ok || r.group != ckNeeds || ag.Key() != a.ck.selAgt {
		return
	}
	a.ck.advance, a.ck.advanceAt = ag.Key(), time.Now()
}

func (a *App) ckTakeAdvance(c *ui.Context) {
	ck := &a.ck
	if ck.advance == "" {
		return
	}
	now := c.Now()
	if due := ck.advanceAt.Add(ckHold + 50*time.Millisecond); now.Before(due) {
		c.After(due.Sub(now))
		return
	}
	if now.Sub(ck.advanceAt) > 5*time.Second || ck.selAgt != ck.advance {
		ck.advance = ""
		return
	}
	r, ok := a.ckSelected()
	if ok && r.group == ckNeeds {
		c.After(100 * time.Millisecond)
		return
	}
	ck.advance = ""
	for _, n := range ck.rows {
		if n.group == ckNeeds && (n.kind == ckRowAgent || n.kind == ckRowItem) {
			a.ckSelect(n)
			return
		}
	}
}

func (a *App) ckAnswered(it daemonclient.AttentionItem, ag client.Agent) {
	ck := &a.ck
	key := ag.Key()
	var after, before *ckRow
	past := false
	for i := range ck.rows {
		r := &ck.rows[i]
		if r.key == ck.sel {
			past = true
			continue
		}
		if r.group != ckNeeds || !r.selectable() || r.agent >= 0 && ck.agents[r.agent].Key() == key {
			continue
		}
		switch {
		case past && after == nil:
			after = r
		case !past && before == nil:
			before = r
		}
	}
	next := after
	if next == nil {
		next = before
	}
	var nextRow ckRow
	if next != nil {
		nextRow = *next
	}
	if ck.answered == nil {
		ck.answered = map[string]ckAnsweredItem{}
	}
	ck.answered[it.ID] = ckAnsweredItem{agent: key, at: time.Now()}
	a.ckKeepAnswered()
	ck.advance = ""
	if next != nil {
		a.ckSelect(nextRow)
	}
}

type ckAnsweredItem struct {
	agent string
	at    time.Time
}

func (a *App) ckKeepAnswered() {
	ck := &a.ck
	if len(ck.answered) == 0 {
		return
	}
	listed := map[string]bool{}
	for _, it := range ck.items {
		listed[it.ID] = true
	}
	for id, x := range ck.answered {
		if !listed[id] || time.Since(x.at) > 10*time.Second {
			delete(ck.answered, id)
		}
	}
	ck.items = slices.DeleteFunc(ck.items, func(x daemonclient.AttentionItem) bool {
		_, gone := ck.answered[x.ID]
		return gone
	})
	still := map[string]bool{}
	for _, it := range ck.items {
		switch it.Kind {
		case daemonclient.AttentionApproval, daemonclient.AttentionPlan, daemonclient.AttentionQuestion, daemonclient.AttentionAsk:
			still[client.Agent{Host: it.Host, Session: it.Session, Window: it.Window}.Key()] = true
		}
	}
	if ck.placedFree == nil {
		ck.placedFree = map[string]bool{}
	}
	for _, x := range ck.answered {
		ck.placedFree[x.agent] = true
		if still[x.agent] {
			continue
		}
		for i := range ck.agents {
			if ck.agents[i].Key() == x.agent && ck.agents[i].State == "needs_input" {
				ck.agents[i].State = "working"
			}
		}
	}
}
