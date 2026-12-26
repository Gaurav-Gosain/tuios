package session

import (
	"maps"
	"slices"
	"sync"
)

type handoffNews struct {
	Changed map[string]int64          `json:"changed,omitempty"`
	Reports map[string]*workerReports `json:"reports,omitempty"`
}

func (t *agentEndTable) handoffNews() handoffNews {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := handoffNews{Changed: maps.Clone(t.changed), Reports: maps.Clone(t.reports)}
	for w, r := range n.Reports {
		n.Reports[w] = &workerReports{Start: r.Start, Sent: maps.Clone(r.Sent)}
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
		val, _ := v.(string)
		if key == "" {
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
