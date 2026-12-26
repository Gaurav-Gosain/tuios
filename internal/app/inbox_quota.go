package app

import (
	"encoding/json"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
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

func (m *OS) quotaTargets() (string, []string) {
	var hosts []string
	var hs []string
	for _, e := range m.inboxAgentsList() {
		host := m.itemMachine(e.Host)
		if federation.IsHostName(host) && quota.Supported(e.Harness) {
			hosts = append(hosts, host)
			hs = append(hs, host+":"+e.Harness)
		}
	}
	slices.Sort(hosts)
	slices.Sort(hs)
	return strings.Join(slices.Compact(hs), ","), slices.Compact(hosts)
}

func (m *OS) fetchQuota() tea.Cmd {
	if m.DaemonClient == nil && m.Inbox.call == nil {
		return nil
	}
	a := &m.Inbox.agents
	harnesses, hosts := m.quotaTargets()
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
	var requests []quota.Request
	for _, host := range hosts {
		call := m.machineCaller(host)
		requests = append(requests, quota.Request{Host: host, Read: func() (json.RawMessage, error) {
			return call("pane-usage", map[string]any{"quota": true}, quota.CallTimeout)
		}})
	}
	return func() tea.Msg {
		msg := quotaMsg{gen: gen}
		for _, r := range quota.Fetch(requests) {
			if r.Err != nil {
				continue
			}
			msg.rows = append(msg.rows, r.Quota...)
			next := now.Add(time.Duration(r.RefreshSeconds) * time.Second)
			if msg.refreshAt.IsZero() || next.Before(msg.refreshAt) {
				msg.refreshAt = next
			}
		}
		if msg.refreshAt.IsZero() {
			return nil
		}
		return msg
	}
}

const (
	quotaAction     = "quota"
	quotaMeterCells = 6
	quotaHigh       = 75
	quotaFull       = 90
)

func (m *OS) quotaShown(now time.Time) []quota.Reading {
	var out []quota.Reading
	for _, r := range m.Inbox.agents.quota.rows {
		r = r.Current(now)
		if !r.At.IsZero() && (r.Top() != nil || len(r.ResetWindows) > 0) && slices.ContainsFunc(m.inboxAgentsList(), func(e sidebarAgentEntry) bool {
			return m.itemMachine(e.Host) == m.itemMachine(r.Host) && e.Harness == r.Harness
		}) {
			r.Host = m.itemMachine(r.Host)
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

func quotaFits(width, height int) bool { return width >= 50 && height >= 16 }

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
	gap := "   "
	if short && !meters {
		gap = " "
	}
	last := ""
	for _, r := range rows {
		w, name, model := r.Top(), quota.Name(r.Harness), quotaModel(r)
		if len(segs) > 0 {
			segs = append(segs, ckSeg{t: gap})
		}
		if notice := r.ResetNotice(); notice != "" && !r.Stale {
			segs = append(segs, ckSeg{t: printableTitle(notice), fg: l.pal.Fg})
			last = r.Harness
			continue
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
		if w == nil {
			segs = append(segs, ckSeg{t: "reset, no new reading yet", fg: l.pal.FgDim})
			continue
		}
		if r.Stale {
			segs = append(segs, ckSeg{t: "old ", fg: l.pal.Warning})
		}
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
		if len(r.ResetWindows) > 0 {
			segs = append(segs, ckSeg{t: ", " + quota.ResetText(r.ResetWindows[0]), fg: l.pal.FgDim})
		}
		if reset := w.Resets(); w.Used >= quotaHigh && reset != "" && !short {
			segs = append(segs, ckSeg{t: ", resets " + printableTitle(reset), fg: l.pal.FgDim})
		}
	}
	return append(segs, ckSeg{t: " " + l.g(ckGlyphExpand), fg: l.pal.FgMute})
}

func (m *OS) drawQuota(c *ckCanvas, l ckLook, y, top int) int {
	rows := m.quotaShown(m.quotaClock())
	if !quotaFits(c.w, c.h) || len(rows) == 0 {
		return 0
	}
	room := c.w - 4
	height := 0
	for len(rows) > 0 && height < c.h/4 {
		i := 1
		for i < len(rows) && rows[i].Host == rows[0].Host {
			i++
		}
		height += m.drawQuotaHost(c, l, y+height, top, room, rows[:i])
		rows = rows[i:]
	}
	return height
}

func (m *OS) drawQuotaHost(c *ckCanvas, l ckLook, y, top, room int, rows []quota.Reading) int {
	host := printableTitle(rows[0].Host) + "  "
	room -= ckWidth(ckSeg{t: host})
	segs := l.quotaSegs(rows, true, false)
	for _, try := range [][2]bool{{false, false}, {true, true}, {false, true}} {
		if ckWidth(segs...) <= room {
			break
		}
		segs = l.quotaSegs(rows, try[0], try[1])
	}
	x := c.text(2, y, c.w-2, append([]ckSeg{{t: host, fg: l.pal.FgDim}}, segs...)...)
	ck := &m.Inbox.ck
	ck.hits = append(ck.hits, ckHit{x0: 2, y0: top + y, x1: x, y1: top + y + 1, kind: ckHitAction, action: quotaAction})
	ck.anchors[quotaAction] = ckAnchor{x: 2, y: y, w: min(x-2, 24)}
	return 1
}

func (m *OS) quotaItems(now time.Time) []ddItem {
	var items []ddItem
	at := now
	for _, r := range m.quotaShown(now) {
		if read := now.Add(-time.Duration(r.Age) * time.Second); read.Before(at) {
			at = read
		}
		name := strings.TrimSpace(printableTitle(r.Host) + " " + quota.Name(r.Harness) + " " + quotaModel(r))
		for _, w := range []*quota.Window{r.Week, r.Short} {
			if w == nil {
				continue
			}
			note := quotaPercent(w) + " of " + w.Period()
			if r.Stale {
				note = "old " + note
			}
			if reset := w.Resets(); reset != "" {
				note += ", resets " + printableTitle(reset)
			}
			items = append(items, ddItem{label: name, note: note, info: true})
			name = ""
		}
		for _, minutes := range r.ResetWindows {
			items = append(items, ddItem{label: name, note: quota.ResetText(minutes), info: true})
			name = ""
		}
	}
	if len(items) > 0 {
		items = append(items, ddItem{label: "Last read", note: units.Waited(at.UnixNano(), now) + " ago", muted: true, info: true})
	}
	return items
}
