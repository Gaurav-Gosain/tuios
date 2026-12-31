package session

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const (
	memoryNotice     = "Low memory"
	memoryNearlyFull = 85
	memoryMuch       = 256 << 20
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
			a.noteOwnNotice(AttentionItem{Kind: AttentionNotice, Name: memoryNotice, Summary: msg})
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
			if label := cmp.Or(AgentName(windowLabelOf(&w), 40), w.AgentHarness); label != "" {
				labels[w.ID] = s.Name() + "/" + label
			}
		}
	}
	return labels, active
}

func (d *Daemon) memorySummary() string {
	if _, pct, ok := readMachineLoad(); ok && pct > 0 && pct < memoryNearlyFull {
		return ""
	}
	labels, active := d.memoryPanes()
	if !active {
		return ""
	}
	return memoryMessage(d.readUsage(), labels)
}

func memoryMessage(rows []usageRow, labels map[string]string) string {
	panes := memoryUsers(rows, labels)
	if panes == "" {
		return ""
	}
	return "Memory is low. " + panes
}

func memoryPaneSummary(rows []usageRow, labels map[string]string) string {
	return cmp.Or(memoryUsers(rows, labels), "Check which programs use the most memory.")
}

func memoryUsers(rows []usageRow, labels map[string]string) string {
	top := slices.Clone(rows)
	sort.Slice(top, func(i, j int) bool {
		return cmp.Or(cmp.Compare(top[j].RSS, top[i].RSS), cmp.Compare(top[i].Window, top[j].Window)) < 0
	})
	var panes []string
	for _, r := range top {
		if r.RSS < memoryMuch || len(panes) == 3 {
			break
		}
		if name := labels[r.Window]; name != "" {
			panes = append(panes, attentionText(name, 40)+" ("+units.Bytes(r.RSS)+")")
		}
	}
	if len(panes) == 0 {
		return ""
	}
	return "These panes use the most memory: " + strings.Join(panes, ", ") + "."
}
