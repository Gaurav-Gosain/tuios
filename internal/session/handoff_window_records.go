package session

import (
	"maps"
	"slices"
	"sync"
	"time"
)

type heldFinish struct {
	Open   *heldTurn `json:"open,omitempty"`
	Window string    `json:"window"`
	Lead   string    `json:"lead"`
	At     int64     `json:"at"`
}

func (d *Daemon) resumeFinishes() {
	d.ends.mu.Lock()
	deferred := d.ends.deferred
	d.ends.deferred = nil
	d.ends.mu.Unlock()
	for _, n := range deferred {
		s := d.sessionHoldingWindow(n.Window)
		if s == nil {
			continue
		}
		w, ok := findWindowState(s.GetState(), n.Window)
		if !ok || !finishState(w.AgentState) {
			continue
		}
		for _, l := range d.newsLeads(childLinkOf(&w)) {
			if l.key() == n.Lead {
				d.ends.add(l, time.Now(), nil, childNews{session: s.Name(), window: n.Window, at: n.At, finished: true, held: n.Open})
			}
		}
	}
}

type handoffNews struct {
	Deferred []heldFinish              `json:"deferred,omitempty"`
	Changed  map[string]int64          `json:"changed,omitempty"`
	Reports  map[string]*workerReports `json:"reports,omitempty"`
}

func (t *agentEndTable) handoffNews() handoffNews {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := handoffNews{Deferred: slices.Clone(t.deferred), Changed: maps.Clone(t.changed), Reports: maps.Clone(t.reports)}
	for w, r := range n.Reports {
		n.Reports[w] = &workerReports{Start: r.Start, Ended: r.Ended, Sent: maps.Clone(r.Sent)}
	}
	return n
}

func (d *Daemon) handoffWindowRecords(dr *handoffDaemon) {
	dr.AgentNews = d.ends.handoffNews()
	if d.plugins != nil {
		d.plugins.mu.Lock()
		for id, p := range d.plugins.panes {
			if dr.PluginPanes == nil {
				dr.PluginPanes = map[string]handoffPluginPane{}
			}
			dr.PluginPanes[id] = handoffPluginPane{Plugin: p.pluginID, Entrypoint: p.entrypoint}
		}
		d.plugins.mu.Unlock()
	}
	dr.ProtocolPanes = stringSyncMap(&d.protocolPanes)
	dr.PaneCreators = stringSyncMap(&d.paneCreators)
	dr.ChildWaits, dr.ProtocolTurns = d.childWaits.handoffState(), d.protoTurns.handoffState()
	dr.ReplyHistory = d.replyHistory.handoffState()
	d.leadMailMu.Lock()
	dr.LeadMail = maps.Clone(d.leadMail)
	d.leadMailMu.Unlock()
	movedWindows.Range(func(k, v any) bool {
		id, _ := k.(string)
		m, _ := v.(*movedFrom)
		if id == "" || m == nil {
			return true
		}
		m.mu.Lock()
		rec := handoffMovedFrom{IDs: slices.Clone(m.ids), Names: slices.Clone(m.names)}
		m.mu.Unlock()
		if dr.MovedWindows == nil {
			dr.MovedWindows = map[string]handoffMovedFrom{}
		}
		dr.MovedWindows[id] = rec
		return true
	})
}

func (d *Daemon) restoreWindowRecords(dr handoffDaemon) {
	d.ends.mu.Lock()
	d.ends.changed, d.ends.reports = dr.AgentNews.Changed, dr.AgentNews.Reports
	d.ends.deferred = dr.AgentNews.Deferred
	d.ends.mu.Unlock()
	if d.plugins != nil && len(dr.PluginPanes) > 0 {
		d.plugins.mu.Lock()
		if d.plugins.panes == nil {
			d.plugins.panes = map[string]pluginPane{}
		}
		for id, p := range dr.PluginPanes {
			d.plugins.panes[id] = pluginPane{pluginID: p.Plugin, entrypoint: p.Entrypoint}
		}
		d.plugins.mu.Unlock()
	}
	d.childWaits.restore(dr.ChildWaits, func(window string, pause *childPause) {
		d.childPauseOver(window, "it went on before the upgrade", pause)
	})
	d.protoTurns.restore(dr.ProtocolTurns)
	d.replyHistory.restore(dr.ReplyHistory)
	d.leadMailMu.Lock()
	d.leadMail = dr.LeadMail
	d.leadMailMu.Unlock()
	for id, protocol := range dr.ProtocolPanes {
		d.markProtocolPane(id, protocol)
	}
	for id, creator := range dr.PaneCreators {
		d.paneCreators.Store(id, creator)
	}
	for id, m := range dr.MovedWindows {
		movedWindows.Store(id, &movedFrom{ids: slices.Clone(m.IDs), names: slices.Clone(m.Names)})
	}
}

func stringSyncMap(m *sync.Map) map[string]string {
	var out map[string]string
	m.Range(func(k, v any) bool {
		key, _ := k.(string)
		val, ok := v.(string)
		if !ok || key == "" {
			return true
		}
		if out == nil {
			out = map[string]string{}
		}
		out[key] = val
		return true
	})
	return out
}
