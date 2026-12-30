package app

import (
	"slices"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

type ckMap struct {
	on       bool
	hosts    map[string]*crewHost
	hostsAt  uint64
	attached string
	gen      uint64
	model    *crewModel
	names    map[string]string
	pulses   []crewPulse
	flash    map[string]crewFlash
	boxes    []crewPlaceBox
	routes   map[int][]crewPoint
	pen      crewPen
	layout   string
	glide    crewGlide
	hall     map[string]int
	cols     []crewColumn
	hallAt   int
	hallTo   int
	reach    int
	spanAt   int
	curves   map[previewKey]*crewCurve
}

func (mp *ckMap) changed() { mp.gen++ }

func (mp *ckMap) rowsKey() uint64 {
	if !mp.on {
		return 0
	}
	return mp.gen + 1
}

// CockpitToggleMap shows the map of the crew, or the agents again.
func (m *OS) CockpitToggleMap() tea.Cmd {
	ck := &m.Inbox.ck
	if ck.board {
		m.CockpitToggleBoard()
	}
	m.crewShow(!ck.mp.on)
	m.saveSidebarState()
	return batchCmds(m.crewMapSync(), m.InboxQuestionFetch())
}

func (m *OS) crewShow(on bool) {
	ck := &m.Inbox.ck
	if ck.mp.on != on {
		m.clearInboxShown()
	}
	ck.mp.on = on
	ck.mp.pulses, ck.mp.flash, ck.mp.boxes = nil, nil, nil
	ck.mp.glide, ck.mp.hall, ck.mp.hallAt, ck.mp.reach = crewGlide{}, nil, 0, 0
	ck.scroll, ck.follow = 0, true
	if on {
		ck.chip, ck.needsOnly, ck.zoom = 0, false, false
		ck.region = ckRegionList
		m.Inbox.threads.open = false
	} else {
		m.crewMapStop()
	}
	m.cockpitTouchRows()
	m.cockpitRows()
	m.cockpitSync()
}

func (m *OS) drawMap(c *ckCanvas, l ckLook, y0, y1, top int, now time.Time) {
	mp := &m.Inbox.ck.mp
	p := &mp.pen
	if mp.model == nil {
		return
	}
	p.begin(m, c, l, top, now)
	p.sel = -1
	p.measure()
	if r, ok := m.cockpitSelected(); ok && r.agent >= 0 {
		if i, ok := mp.model.byKey[agentKey(m.Inbox.ck.agents[r.agent])]; ok {
			p.sel = i
		}
	}
	if len(mp.model.nodes) == 0 {
		p.empty(y0, y1)
		p.flush()
		return
	}
	p.markWay()
	layout := m.crewLayout()
	strip := y0
	y0 += p.floor(y0, layout != config.AgentsMapMachines)
	question := p.questionLines(y0, y1)
	if len(question) > 0 {
		y1 -= len(question) + 2
	}
	switch layout {
	case config.AgentsMapMachines:
		p.drawHalls(y0, y1)
	case config.AgentsMapTime:
		if p.w < 24 || y1-y0 < 3 {
			p.text(0, y0, 0, "Enlarge the window.", l.pal.Fg)
		} else {
			p.drawTime(y0, y1)
			if y0 > strip {
				p.timeKey(strip)
			}
		}
	default:
		p.drawLine(y0, y1)
	}
	p.dropCurves()
	p.drawPulses()
	p.glide(y0, y1)
	if len(question) > 0 {
		p.questionCard(y1, question)
	}
	p.flush()
}

func (p *crewPen) floor(y int, machines bool) int {
	pal := &p.l.pal
	quota := p.m.quotaShown(p.now)
	if !machines && len(quota) == 0 {
		return 0
	}
	byHost := map[string][]int{}
	var hosts []string
	for i := range p.mod.nodes {
		h := p.mod.nodes[i].e.Host
		if byHost[h] == nil {
			hosts = append(hosts, h)
		}
		byHost[h] = append(byHost[h], i)
	}
	x := 2
	wide := p.w >= 130
	if !machines {
		hosts = nil
	}
	for _, h := range hosts {
		ids := byHost[h]
		cpu, mem, measured := p.mod.load(ids)
		segs := []ckSeg{{t: ckTrunc(p.m.ckMachine(h), 20) + " ", fg: pal.FgDim}}
		var after []ckSeg
		cores := p.hostCores(h)
		switch {
		case !measured:
			after = []ckSeg{{t: plural.Count(len(ids), "agent"), fg: pal.FgMute}}
		case cores > 0:
			after = []ckSeg{{t: strconv.Itoa(int(cpu/float64(cores)+0.5)) + "%", fg: pal.Fg, attrs: ckBold}}
		default:
			after = []ckSeg{{t: crewCores(cpu), fg: pal.Fg, attrs: ckBold}}
		}
		if measured && wide {
			after = append(after, ckSeg{t: "  " + crewMemory(mem), fg: pal.FgMute})
		}
		bar := 0
		if measured && wide {
			bar = 13
		}
		if x+ckWidth(segs...)+bar+ckWidth(after...) > p.w-2 {
			break
		}
		x = p.put(x, y, 0, segs...)
		if bar > 0 {
			full := float64(cores) * 100
			if cores == 0 {
				full = max(cpu*1.3, 1600)
			}
			p.graph(x, y, 12, 1, ids, 12, true, full, pal.Busy)
			x += bar
		}
		x = p.put(x, y, 0, after...) + 3
	}
	if rows := quota; len(rows) > 0 {
		for _, try := range [][2]bool{{true, false}, {false, false}, {true, true}, {false, true}} {
			segs := p.l.quotaSegs(rows, try[0], try[1])
			w := ckWidth(segs...)
			if x+w+3 > p.w-2 {
				continue
			}
			at := p.putR(p.w-2, y, segs...)
			ck := &p.m.Inbox.ck
			ck.hits = append(ck.hits, ckHit{x0: at, y0: p.top + y, x1: p.w - 2, y1: p.top + y + 1, kind: ckHitAction, action: quotaAction})
			ck.anchors[quotaAction] = ckAnchor{x: at, y: y, w: min(w, 24)}
			break
		}
	}
	if p.h < 32 {
		return 1
	}
	return 2
}

func (p *crewPen) empty(y0, y1 int) {
	const w = 34
	x, y := (p.w-w)/2, max((y0+y1)/2-5, y0)
	if p.w < w+4 || y1-y0 < 10 {
		p.text(2, y0, 0, "No agent works for you yet.", p.l.pal.FgDim)
		return
	}
	ink := p.lineInk()
	p.path(0, crewLineLow, ink, crewPoint{x + w/2, y + 4}, crewPoint{x + w/2, y + 7})
	p.frame(x, y, w, 5, crewLineCard, ink)
	p.put(x+1, y, 0, ckSeg{t: " You ", fg: p.l.pal.Fg, attrs: ckBold})
	words := "No agent works for you yet."
	if p.m.cockpitNarrowed() {
		words = "No agent matches the search."
	}
	p.text(x+2, y+2, 0, words, p.l.pal.FgDim)
	p.frame(x+3, y+7, w-6, 3, crewLineCard, p.l.edge)
	key := p.m.inboxKeyOr(config.ActionInboxNewAgent, "n")
	p.put(x+5, y+8, 0, ckSeg{t: key, fg: p.l.pal.AccentBright, attrs: ckBold}, ckSeg{t: " starts an agent", fg: p.l.pal.FgDim})
}

func (m *OS) mapKey(action string) (tea.Cmd, bool) {
	ck := &m.Inbox.ck
	if action == config.ActionInboxMap {
		return m.CockpitToggleMap(), true
	}
	if !ck.mp.on {
		return nil, false
	}
	switch action {
	case config.ActionInboxUp:
		m.crewStep(0, -1)
	case config.ActionInboxDown:
		m.crewStep(0, 1)
	case config.ActionInboxBack:
		m.crewStep(-1, 0)
	case config.ActionInboxOpen:
		m.crewStep(1, 0)
	case config.ActionInboxBoardLayout:
		m.crewNextLayout()
	case config.ActionInboxTabPrev:
		m.crewReach(1)
	case config.ActionInboxTabNext:
		m.crewReach(-1)
	case config.ActionInboxFirst:
		m.crewSelect(0)
	case config.ActionInboxLast:
		m.crewSelect(len(m.cockpitRows()) - 1)
	case config.ActionInboxReply, config.ActionInboxWrite:
		m.crewShow(false)
		return nil, false
	case config.ActionInboxAllow, config.ActionInboxAllowAlways, config.ActionInboxReject, config.ActionInboxDenyReason, config.ActionInboxPeek:
		m.crewShow(false)
	case config.ActionInboxSort, config.ActionInboxFilter, config.ActionInboxFold, config.ActionInboxPin, config.ActionInboxCompare,
		config.ActionInboxPageUp, config.ActionInboxPageDown, config.ActionInboxExpand,
		config.ActionInboxListNarrower, config.ActionInboxListWider, config.ActionInboxSide, config.ActionInboxZoom, config.ActionInboxViewList,
		config.ActionInboxRegionNext, config.ActionInboxRegionPrev, config.ActionInboxDetailDown, config.ActionInboxDetailUp,
		config.ActionInboxMark, config.ActionInboxMarkAll:
	default:
		return nil, false
	}
	return nil, true
}

func (m *OS) crewSelect(row int) {
	if row < 0 || row >= len(m.cockpitRows()) {
		return
	}
	m.cockpitSetCursor(row)
	m.Inbox.ck.pending = ""
	m.cockpitTouch()
	m.cockpitReplyFollow()
	m.cockpitSync()
}

func (m *OS) crewStep(dx, dy int) {
	mp := &m.Inbox.ck.mp
	rows := m.cockpitRows()
	mod := mp.model
	if mod == nil || len(rows) == 0 {
		return
	}
	r, ok := m.cockpitSelected()
	if !ok {
		m.crewSelect(0)
		return
	}
	at, ok := mod.byKey[agentKey(m.Inbox.ck.agents[r.agent])]
	if !ok {
		return
	}
	var to int
	switch layout := m.crewLayout(); {
	case layout == config.AgentsMapMachines:
		to = mp.stepHalls(at, dx, dy)
	case layout == config.AgentsMapTime && dy != 0:
		to = mod.stepTime(at, dy)
	default:
		to = mod.step(mp.boxes, at, dx, dy)
	}
	if to >= 0 && to != at {
		m.cockpitSelectKey(mod.nodes[to].row.key)
		m.cockpitReplyFollow()
	}
}

func (mod *crewModel) step(boxes []crewPlaceBox, at, dx, dy int) int {
	var from *crewPlaceBox
	for k := range boxes {
		if boxes[k].node == at {
			from = &boxes[k]
		}
	}
	if at == mod.lead {
		if dx > 0 || dy > 0 {
			return mod.crewStart(0)
		}
		return -1
	}
	k := mod.nodes[at].crew
	g := &mod.crews[k]
	if g.head == at {
		switch {
		case dx > 0:
			return g.members[0]
		case dy > 0:
			return mod.crewStart(k + 1)
		case dy < 0 && k > 0:
			return mod.crewStart(k - 1)
		case g.fromYou:
			return -1
		}
		return mod.lead
	}
	if to := nearestCrewBox(boxes, from, g.members, dx, dy); to >= 0 {
		return to
	}
	switch {
	case dy > 0:
		if to := unseenCrew(boxes, g.members, at); to >= 0 {
			return to
		}
		if k+1 < len(mod.crews) {
			if to := nearestCrewBox(boxes, from, mod.crews[k+1].members, dx, dy); to >= 0 {
				return to
			}
		}
		return mod.crewStart(k + 1)
	case dy < 0 && k > 0:
		if to := nearestCrewBox(boxes, from, mod.crews[k-1].members, dx, dy); to >= 0 {
			return to
		}
	case dx > 0:
		return -1
	}
	switch {
	case g.head >= 0:
		return g.head
	case dy < 0 && k > 0:
		return mod.crewStart(k - 1)
	case !g.fromYou:
		return mod.lead
	}
	return -1
}

func (mod *crewModel) crewStart(k int) int {
	if k < 0 || k >= len(mod.crews) {
		return -1
	}
	return mod.crews[k].all()[0]
}

func nearestCrewBox(boxes []crewPlaceBox, from *crewPlaceBox, among []int, dx, dy int) int {
	if from == nil {
		return -1
	}
	best, score := -1, 1<<30
	for _, b := range boxes {
		if b.node == from.node || !slices.Contains(among, b.node) {
			continue
		}
		far, off := (b.x0-from.x0)*dx, max(b.y0-from.y0, from.y0-b.y0)
		beside := b.y0 < from.y1 && b.y1 > from.y0
		if dy != 0 {
			far, off = (b.y0-from.y0)*dy, 0
			beside = b.x0 < from.x1 && b.x1 > from.x0
		}
		if beside && far > 0 && far*4+off < score {
			best, score = b.node, far*4+off
		}
	}
	return best
}

func unseenCrew(boxes []crewPlaceBox, members []int, at int) int {
	for _, i := range members[slices.Index(members, at)+1:] {
		if !slices.ContainsFunc(boxes, func(b crewPlaceBox) bool { return b.node == i }) {
			return i
		}
	}
	return -1
}

func (m *OS) mapHints() []overlay.Hint {
	pair := func(a, b, label string) []overlay.Hint {
		ka, kb := m.inboxKey(a), m.inboxKey(b)
		if ka == "" || kb == "" {
			return nil
		}
		return []overlay.Hint{{Key: ka + " " + kb, Label: label}}
	}
	along := "along the line"
	if m.crewLayout() == config.AgentsMapMachines {
		along = "next crew"
	}
	var hints []overlay.Hint
	if r, ok := m.cockpitSelected(); ok && r.mapQuestion() {
		if m.inboxOnScreen(&r.item) {
			hints = append(hints, overlay.Hint{Key: inboxAskKeys(r.item), Label: "answer"})
		} else {
			hints = append(hints, m.keyHints(config.ActionInboxMap, "open choices")...)
		}
	}
	if m.crewLayout() == config.AgentsMapTime {
		hints = append(hints, m.keyHints(config.ActionInboxTabPrev, "Show more history", config.ActionInboxTabNext, "Show less history")...)
	}
	hints = append(hints, pair(config.ActionInboxBack, config.ActionInboxOpen, along)...)
	hints = append(hints, pair(config.ActionInboxDown, config.ActionInboxUp, "card")...)
	if _, ok := m.cockpitAgent(); ok {
		hints = append(hints, m.keyHints(config.ActionInboxGo, "open pane", config.ActionInboxReply, "reply")...)
	}
	if m.Inbox.ck.groupN[ckNeeds] > 0 {
		hints = append(hints, m.keyHints(config.ActionInboxNextNeeds, "next needs you")...)
	}
	if m.crewLayout() != config.AgentsMapTime {
		hints = append(hints, m.keyHints(config.ActionInboxTabPrev, "back in time")...)
	}
	hints = append(hints, m.keyHints(config.ActionInboxBoardLayout, "next layout", config.ActionInboxNewAgent, "new agent", config.ActionInboxMap, "agents", config.ActionInboxBoard, "board",
		config.ActionInboxSelect, "search")...)
	hints = append(hints, overlay.Hint{Key: "?", Label: "all keys"})
	return append(hints, m.cockpitEscHints()...)
}
