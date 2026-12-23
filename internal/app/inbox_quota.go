package app

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/quota"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

type quotaMsg struct {
	rows      []quota.Reading
	refreshAt time.Time
	gen       uint64
}

func (m *OS) quotaClock() time.Time {
	if m.Inbox.agents.quotaNow != nil {
		return m.Inbox.agents.quotaNow()
	}
	return time.Now()
}

func (m *OS) localQuotaHarnesses() string {
	var hs []string
	for _, e := range m.inboxAgentsList() {
		if e.Host == "" && quota.Supported(e.Harness) {
			hs = append(hs, e.Harness)
		}
	}
	if len(hs) == 0 {
		return ""
	}
	slices.Sort(hs)
	return strings.Join(slices.Compact(hs), ",")
}

func (m *OS) fetchQuota() tea.Cmd {
	if m.DaemonClient == nil && m.Inbox.call == nil {
		return nil
	}
	a := &m.Inbox.agents
	harnesses := m.localQuotaHarnesses()
	if harnesses == "" {
		a.quota = quotaMsg{}
		a.quotaHarnesses = ""
		a.quotaGen++
		return nil
	}
	now := m.quotaClock()
	if harnesses == a.quotaHarnesses && now.Before(a.quota.refreshAt) {
		return nil
	}
	a.quotaHarnesses = harnesses
	a.quota.refreshAt = time.Time{}
	a.quotaGen++
	gen := a.quotaGen
	call := m.inboxActCaller()
	return func() tea.Msg {
		raw, err := call("pane-usage", map[string]any{"quota": true}, quota.CallTimeout)
		var res struct {
			Quota          []quota.Reading `json:"quota"`
			RefreshSeconds int64           `json:"quota_refresh_seconds"`
		}
		if err != nil || jsonx.Unmarshal(raw, &res) != nil {
			return nil
		}
		return quotaMsg{rows: res.Quota, refreshAt: now.Add(time.Duration(res.RefreshSeconds) * time.Second), gen: gen}
	}
}

const (
	quotaAction     = "quota"
	quotaMeterCells = 6
	quotaHigh       = 75
	quotaFull       = 90
)

func (m *OS) quotaShown() []quota.Reading {
	var out []quota.Reading
	for _, r := range m.Inbox.agents.quota.rows {
		if !r.At.IsZero() && r.Top() != nil && slices.ContainsFunc(m.inboxAgentsList(), func(e sidebarAgentEntry) bool { return e.Host == "" && e.Harness == r.Harness }) {
			out = append(out, r)
		}
	}
	return out
}

func quotaModel(r quota.Reading) string {
	name := printableTitle(r.Model)
	if i := len(name) - len(" models"); i > 0 && strings.EqualFold(name[i:], " models") {
		name = name[:i]
	}
	return name
}

func quotaPercent(w *quota.Window) string { return strconv.Itoa(int(w.Used+0.5)) + "%" }

func (l ckLook) quotaInk(used float64) color.Color {
	switch {
	case used >= quotaFull:
		return l.pal.Warn
	case used >= quotaHigh:
		return l.pal.Warning
	}
	return l.pal.Fg
}

func (l ckLook) quotaSegs(rows []quota.Reading, meters, short bool) []ckSeg {
	on, off := settingsMeterGlyphs()
	var segs []ckSeg
	last := ""
	for _, r := range rows {
		w, name, model := r.Top(), quota.Name(r.Harness), quotaModel(r)
		if len(segs) > 0 {
			segs = append(segs, ckSeg{t: strings.Repeat(" ", 3)})
		}
		if short && model != "" {
			name, model = model, ""
		}
		if model == "" || last != r.Harness {
			segs = append(segs, ckSeg{t: name + " ", fg: l.pal.FgDim})
		}
		if model != "" {
			segs = append(segs, ckSeg{t: model + " ", fg: l.pal.FgDim})
		}
		last = r.Harness
		ink := l.quotaInk(w.Used)
		if meters {
			n := min(max(int(w.Used/100*quotaMeterCells+0.5), 0), quotaMeterCells)
			if n == 0 && w.Used > 0 {
				n = 1
			}
			bar := l.pal.Accent
			if w.Used >= quotaHigh {
				bar = ink
			}
			segs = append(segs, ckSeg{t: strings.Repeat(on, n), fg: bar}, ckSeg{t: strings.Repeat(off, quotaMeterCells-n) + " ", fg: l.pal.FgMute})
		}
		segs = append(segs, ckSeg{t: quotaPercent(w), fg: ink, attrs: ckBold})
		if w == r.Short {
			segs = append(segs, ckSeg{t: " of " + w.Period(), fg: l.pal.FgDim})
		}
		if reset := w.Resets(); w.Used >= quotaHigh && reset != "" && !short {
			segs = append(segs, ckSeg{t: ", resets " + printableTitle(reset), fg: l.pal.FgDim})
		}
	}
	return append(segs, ckSeg{t: " " + l.g(ckGlyphExpand), fg: l.pal.FgMute})
}

func (m *OS) drawQuota(c *ckCanvas, l ckLook, y, top int) int {
	rows := m.quotaShown()
	if c.h < 16 || c.w < 50 || len(rows) == 0 {
		return 0
	}
	room := c.w - 4
	segs := l.quotaSegs(rows, true, false)
	for _, try := range [][2]bool{{false, false}, {true, true}, {false, true}} {
		if ckWidth(segs...) <= room {
			break
		}
		segs = l.quotaSegs(rows, try[0], try[1])
	}
	x := c.text(2, y, 2+room, segs...)
	ck := &m.Inbox.ck
	ck.hits = append(ck.hits, ckHit{x0: 2, y0: top + y, x1: x, y1: top + y + 1, kind: ckHitAction, action: quotaAction})
	ck.anchors[quotaAction] = ckAnchor{x: 2, y: y, w: min(x-2, 24)}
	return 1
}

func (m *OS) quotaItems(now time.Time) []ddItem {
	var items []ddItem
	at := now
	for _, r := range m.quotaShown() {
		if r.At.Before(at) {
			at = r.At
		}
		name := strings.TrimSpace(quota.Name(r.Harness) + " " + quotaModel(r))
		for _, w := range []*quota.Window{r.Week, r.Short} {
			if w == nil {
				continue
			}
			note := quotaPercent(w) + " of " + w.Period()
			if reset := w.Resets(); reset != "" {
				note += ", resets " + printableTitle(reset)
			}
			items = append(items, ddItem{label: name, note: note, info: true})
			name = ""
		}
	}
	if len(items) > 0 {
		items = append(items, ddItem{label: "Last read", note: units.Waited(at.UnixNano(), now) + " ago", muted: true, info: true})
	}
	return items
}
