package app

import (
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type crewClass uint8

const (
	crewNeeds crewClass = iota
	crewStopped
	crewWorks
	crewUnknown
	crewReview
	crewQuiet
	crewClasses
)

type crewNode struct {
	e        sidebarAgentEntry
	row      ckRow
	key      string
	class    crewClass
	up       int
	gone     string
	kids     []int
	crew     int
	size     int
	work     string
	last     string
	model    string
	context  int
	cpu      float64
	mem      int64
	measured bool
	usage    *crewUsage
	at       int64
	start    int64
	states   []session.CrewMark
}

type crewGroup struct {
	head    int
	members []int
	fromYou bool
	gone    bool
}

type crewModel struct {
	attached string
	local    string
	nodes    []crewNode
	byID     map[string]int
	byKey    map[string]int
	lead     int
	crews    []crewGroup
	events   []crewLine
	names    map[string]string
}

type crewLine struct {
	at       int64
	from, to string
	a, b     int
	kind     string
	title    string
	linked   bool
}

func crewClassOf(e sidebarAgentEntry) crewClass {
	switch e.State {
	case "needs_input":
		return crewNeeds
	case "errored", "limit_reached":
		return crewStopped
	case "working":
		return crewWorks
	case "unknown":
		return crewUnknown
	case "done":
		if !e.DoneSeen {
			return crewReview
		}
	}
	return crewQuiet
}

func (m *OS) crewRows(list []sidebarAgentEntry, now time.Time) []ckRow {
	ck := &m.Inbox.ck
	oneLine := ck.oneLine
	ck.oneLine = false
	rows := m.buildCockpitRows(nil, list, now)
	ck.oneLine = oneLine
	seen := map[int]bool{}
	var agents []ckRow
	add := func(r ckRow) {
		if r.kind != ckRowAgent || r.agent < 0 || seen[r.agent] || list[r.agent].WindowID == "" {
			return
		}
		seen[r.agent] = true
		r.lines = 1
		agents = append(agents, r)
	}
	for _, r := range rows {
		add(r)
		for _, h := range r.hidden {
			add(h)
		}
	}
	mod := m.buildCrewModel(list, agents)
	ck.mp.model = mod
	out := make([]ckRow, 0, len(agents))
	for _, i := range mod.order() {
		out = append(out, mod.nodes[i].row)
	}
	return out
}

func (m *OS) buildCrewModel(list []sidebarAgentEntry, rows []ckRow) *crewModel {
	mp := &m.Inbox.ck.mp
	mod := &crewModel{attached: m.attachedMachine(), local: m.ckMachine(""), byID: map[string]int{}, byKey: map[string]int{}, lead: -1}
	if mp.names == nil {
		mp.names = map[string]string{}
	}
	mod.names = mp.names
	for _, r := range rows {
		e := list[r.agent]
		n := crewNode{e: e, row: r, key: agentKey(e), class: crewClassOf(e), up: -1, crew: -1, at: e.StateAt,
			last: printableTitle(e.Message), context: -1}
		if h := mp.hosts[e.Host]; h != nil {
			if a, ok := h.agents[e.WindowID]; ok {
				n.work, n.model = printableTitle(session.CrewTaskTitle(a.Work)), printableTitle(a.Model)
				n.start, n.states = a.Started, a.States
				if n.last == "" {
					n.last = printableTitle(a.Message)
				}
				if a.Context != nil && a.Context.Percent != nil {
					n.context = int(*a.Context.Percent)
				}
			}
			if u := h.samples[e.WindowID]; u != nil {
				p := u.points[len(u.points)-1]
				n.usage, n.mem, n.measured = u, p.Memory, p.CPU != nil
				if p.CPU != nil {
					n.cpu = *p.CPU
				}
			}
		}
		if n.class == crewNeeds && r.hasItem && r.item.Summary != "" {
			n.last = printableTitle(r.item.Summary)
		}
		i := len(mod.nodes)
		mod.nodes = append(mod.nodes, n)
		mod.byID[e.WindowID], mod.byKey[n.key] = i, i
		if e.Title != "" {
			mp.names[e.WindowID] = printableTitle(e.Title)
		}
	}
	mod.link(mp.hosts)
	mod.group()
	mod.readEvents(mp.hosts)
	return mod
}

func (mod *crewModel) link(hosts map[string]*crewHost) {
	for i := range mod.nodes {
		n := &mod.nodes[i]
		parent := ""
		if h := hosts[n.e.Host]; h != nil {
			if a, ok := h.agents[n.e.WindowID]; ok {
				switch {
				case a.LinkLead != nil:
					parent = a.LinkLead.Window
				case a.Parent != nil:
					parent = a.Parent.Window
				}
			}
		}
		if parent == "" && n.e.Parent != nil {
			parent = n.e.Parent.Window
		}
		if parent == "" || parent == n.e.WindowID {
			continue
		}
		p, ok := mod.byID[parent]
		if !ok {
			n.gone = parent
			continue
		}
		loop := false
		for q := p; q >= 0; q = mod.nodes[q].up {
			if q == i {
				loop = true
				break
			}
		}
		if !loop {
			n.up = p
		}
	}
	for i := range mod.nodes {
		if up := mod.nodes[i].up; up >= 0 {
			mod.nodes[up].kids = append(mod.nodes[up].kids, i)
		}
		for q := i; q >= 0; q = mod.nodes[q].up {
			mod.nodes[q].size++
		}
	}
}

func (mod *crewModel) under(i int) []int {
	var out []int
	for _, k := range mod.nodes[i].kids {
		out = append(out, k)
		out = append(out, mod.under(k)...)
	}
	return out
}

func (mod *crewModel) group() {
	var roots []int
	for i := range mod.nodes {
		if mod.nodes[i].up < 0 {
			roots = append(roots, i)
		}
	}
	for _, r := range roots {
		if s := mod.nodes[r].size; s > 1 && (mod.lead < 0 || s > mod.nodes[mod.lead].size) {
			mod.lead = r
		}
	}
	add := func(g crewGroup) {
		sort.SliceStable(g.members, func(a, b int) bool {
			return mod.nodes[g.members[a]].class < mod.nodes[g.members[b]].class
		})
		for _, k := range g.members {
			mod.nodes[k].crew = len(mod.crews)
		}
		if g.head >= 0 {
			mod.nodes[g.head].crew = len(mod.crews)
		}
		mod.crews = append(mod.crews, g)
	}
	split := func(from []int, fromYou bool) (loose []int) {
		for _, k := range from {
			if k == mod.lead {
				continue
			}
			if len(mod.nodes[k].kids) > 0 {
				add(crewGroup{head: k, members: mod.under(k), fromYou: fromYou})
				continue
			}
			loose = append(loose, k)
		}
		return loose
	}
	if mod.lead >= 0 {
		if loose := split(mod.nodes[mod.lead].kids, false); len(loose) > 0 {
			add(crewGroup{head: -1, members: loose})
		}
	}
	loose := split(roots, true)
	gone := map[string][]int{}
	var ids []string
	var yours []int
	for _, k := range loose {
		id := mod.nodes[k].gone
		if id == "" {
			yours = append(yours, k)
			continue
		}
		if gone[id] == nil {
			ids = append(ids, id)
		}
		gone[id] = append(gone[id], k)
	}
	if len(yours) > 0 {
		add(crewGroup{head: -1, members: yours, fromYou: true})
	}
	for _, id := range ids {
		add(crewGroup{head: -1, members: gone[id], fromYou: true, gone: true})
	}
}

func (mod *crewModel) order() []int {
	var out []int
	if mod.lead >= 0 {
		out = append(out, mod.lead)
	}
	for _, g := range mod.crews {
		if g.head >= 0 {
			out = append(out, g.head)
		}
		out = append(out, g.members...)
	}
	return out
}

func (g crewGroup) all() []int { return crewIDs(g.head, g.members) }

//go:noinline
func crewIDs(head int, members []int) []int {
	if head < 0 {
		return members
	}
	return append([]int{head}, members...)
}

//go:noinline
func (mod *crewModel) counts(ids []int) (n [crewClasses]int) {
	for _, i := range ids {
		n[mod.nodes[i].class]++
	}
	return n
}

//go:noinline
func (mod *crewModel) load(ids []int) (cpu float64, mem int64, measured bool) {
	for _, i := range ids {
		n := &mod.nodes[i]
		cpu += n.cpu
		mem += n.mem
		measured = measured || n.measured
	}
	return cpu, mem, measured
}

func (mod *crewModel) name(id string) string {
	if i, ok := mod.byID[id]; ok {
		if t := printableTitle(mod.nodes[i].e.Title); t != "" {
			return t
		}
	}
	if t := mod.names[id]; t != "" {
		return t
	}
	if id == "" {
		return "You"
	}
	return shortWindowLabel(printableTitle(id))
}

func (mod *crewModel) node(id string) int {
	if i, ok := mod.byID[id]; ok {
		return i
	}
	return -1
}

func crewEnd(id string) string {
	if id == "shell" || id == session.AgentInboxHuman {
		return ""
	}
	return id
}

func crewEventTold(e session.CrewEvent) bool {
	return e.Kind != "read" && e.From != "tuios"
}

func crewNotice(e session.CrewEvent) bool {
	return e.Kind == "mail" && strings.HasPrefix(e.Title, "Your agent “")
}

func (mod *crewModel) linkedSender(e session.CrewEvent) (string, int) {
	if e.FromPane && e.From != "" {
		if i := mod.node(e.From); i >= 0 {
			host := mod.nodes[i].e.Host
			if strings.EqualFold(host, e.FromHost) || host == "" && (strings.EqualFold(mod.attached, e.FromHost) || strings.EqualFold(mod.local, e.FromHost)) {
				return mod.name(e.From), i
			}
		}
	}
	return ckHostLabel(e.FromHost), -1
}

func (mod *crewModel) readEvents(hosts map[string]*crewHost) {
	for _, h := range hosts {
		for _, e := range h.events {
			if e.Kind == "started" && e.To != "" && e.Title != "" && mod.names[e.To] == "" {
				mod.names[e.To] = printableTitle(e.Title)
			}
		}
	}
	for _, h := range hosts {
		for _, e := range h.events {
			if !crewEventTold(e) || crewNotice(e) {
				continue
			}
			from, to := crewEnd(e.From), crewEnd(e.To)
			line := crewLine{at: e.At, from: mod.name(from), to: mod.name(to),
				a: mod.node(from), b: mod.node(to), kind: e.Kind, title: printableTitle(strings.ReplaceAll(e.Title, "\n", " "))}
			if e.Kind == "prompt" {
				line.title = session.CrewTaskTitle(line.title)
			}
			if e.Kind == "mail" && e.FromHost != "" {
				line.linked = true
				line.from, line.a = mod.linkedSender(e)
			}
			mod.events = append(mod.events, line)
		}
	}
	sort.SliceStable(mod.events, func(i, j int) bool { return mod.events[i].at > mod.events[j].at })
}
