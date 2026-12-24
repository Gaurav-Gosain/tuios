package session

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const (
	memoryNotice     = "Low memory"
	memoryNearlyFull = 85
)

func (d *Daemon) memoryMonitor() {
	watchPressure(d.ctx, func() { d.oom.pressure(time.Now()) }, pressureHandler(d.attention, d.memorySummary))
}

func pressureHandler(a *attentionStore, summary func() string) func(bool) {
	warned := false
	return func(low bool) {
		if low == warned {
			return
		}
		if !low {
			a.closeConfigNotice(memoryNotice)
			warned = false
			return
		}
		if msg := summary(); msg != "" {
			a.noteConfigNotice(memoryNotice, msg)
			warned = true
		}
	}
}

func (d *Daemon) memoryPanes() (map[string]string, bool) {
	labels := map[string]string{}
	active := false
	for _, s := range d.manager.AllSessions() {
		for _, w := range s.GetState().Windows {
			if w.Host != "" {
				continue
			}
			if isAgentWindow(w) {
				if p := s.GetPTY(w.PTYID); p != nil && !p.IsExited() {
					active = true
				}
			}
			label := w.CustomName
			if label == "" {
				label = w.ID[:min(8, len(w.ID))]
			}
			labels[w.ID] = s.Name() + "/" + label
		}
	}
	return labels, active
}

func (d *Daemon) memorySummary() string {
	labels, active := d.memoryPanes()
	if !active {
		return ""
	}
	if _, pct, ok := readMachineLoad(); ok && pct > 0 && pct < memoryNearlyFull {
		return ""
	}
	return memoryMessage(d.readUsage(), labels)
}

func memoryMessage(rows []usageRow, labels map[string]string) string {
	return "Memory is low. " + memoryPaneSummary(rows, labels)
}

func memoryPaneSummary(rows []usageRow, labels map[string]string) string {
	top := slices.Clone(rows)
	sortx.SortFunc(top, func(a, b usageRow) int { return cmp.Or(cmp.Compare(b.RSS, a.RSS), cmp.Compare(a.Window, b.Window)) })
	var panes []string
	for _, r := range top {
		if r.RSS <= 0 || len(panes) == 3 {
			break
		}
		if name := labels[r.Window]; name != "" {
			panes = append(panes, attentionText(name, 40)+" ("+units.Bytes(r.RSS)+")")
		}
	}
	if len(panes) == 0 {
		return "Check which programs use the most memory."
	}
	return "These panes use the most memory: " + strings.Join(panes, ", ") + "."
}
