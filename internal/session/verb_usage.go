package session

import (
	"encoding/json"
	"runtime"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/quota"
)

const usageMinGap = 400 * time.Millisecond

type procStat struct {
	cpu time.Duration
	rss int64
	pct float64
}

type usageRow struct {
	measured bool
	Session  string  `json:"session"`
	Window   string  `json:"window"`
	PID      int     `json:"pid"`
	CPU      float64 `json:"cpu_pct"`
	RSS      int64   `json:"rss"`
	Procs    int     `json:"procs"`
}

type usageCache struct {
	quotas quota.Cache
	mu     sync.Mutex
	at     time.Time
	cpu    map[int]time.Duration
	rows   []usageRow
}

func (a *attentionStore) noteQuotaReset(name, message string) {
	it := AttentionItem{Kind: AttentionNotice, Name: name, Summary: attentionText(message, attentionMaxSummary), noPush: true}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeKeyLocked(attentionItemKey(&it), AttentionClosedResolved)
	a.upsertLocked(it)
}

func (d *Daemon) verbPaneUsage(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Plans   bool   `json:"plans"`
		Quota   bool   `json:"quota"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	only := ""
	if p.Session != "" {
		sess, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		only = sess.Name()
	}
	rows := make([]usageRow, 0)
	for _, r := range d.readUsage() {
		if only == "" || r.Session == only {
			rows = append(rows, r)
		}
	}
	load1, memPct, ok := readMachineLoad()
	result := map[string]any{
		"supported": usageSupported,
		"panes":     rows,
		"machine":   map[string]any{"cores": runtime.NumCPU(), "load1": load1, "mem_pct": memPct, "load_ok": ok},
	}
	if p.Plans {
		readings, next := d.usage.quotas.Plans(d.ctx)
		result["quota"] = append([]quota.Reading{}, readings...)
		result["quota_refresh_seconds"] = max(0, int64(time.Until(next)/time.Second))
	} else if p.Quota {
		active := map[string]bool{}
		for _, sess := range d.manager.AllSessions() {
			if only != "" && sess.Name() != only {
				continue
			}
			for _, w := range sess.GetState().Windows {
				if w.Host != "" || !quota.Supported(w.AgentHarness) {
					continue
				}
				if pty := sess.GetPTY(w.PTYID); pty != nil && !pty.IsExited() {
					active[w.AgentHarness] = true
				}
			}
		}
		readings, next := d.usage.quotas.Read(d.ctx, active)
		result["quota"] = append([]quota.Reading{}, readings...)
		result["quota_refresh_seconds"] = max(0, int64(time.Until(next)/time.Second))
	}
	return result, nil
}

func (d *Daemon) readUsage() []usageRow {
	c := &d.usage
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if !usageSupported || !c.at.IsZero() && now.Sub(c.at) < usageMinGap {
		return c.rows
	}
	roots := map[int]paneProc{}
	for _, sess := range d.manager.AllSessions() {
		for _, w := range sess.GetState().Windows {
			if w.Host != "" {
				continue
			}
			if pty := sess.GetPTY(w.PTYID); pty != nil {
				if pid := pty.ShellPID(); pid > 0 {
					roots[pid] = paneProc{session: sess.Name(), window: w.ID}
				}
			}
		}
	}
	owner, stats := procUsage(roots)
	return c.sumUsage(now, roots, owner, stats)
}

func (c *usageCache) sumUsage(now time.Time, roots, owner map[int]paneProc, stats map[int]*procStat) []usageRow {
	byPane := map[paneProc]*usageRow{}
	for pid, pp := range roots {
		byPane[pp] = &usageRow{Session: pp.session, Window: pp.window, PID: pid}
	}
	cpu := make(map[int]time.Duration, len(stats))
	gap := now.Sub(c.at).Seconds()
	for pid, pp := range owner {
		r, st := byPane[pp], stats[pid]
		if r == nil || st == nil {
			continue
		}
		r.Procs++
		r.RSS += st.rss
		cpu[pid] = st.cpu
		switch {
		case st.pct > 0 || runtime.GOOS == "darwin":
			r.measured = true
			r.CPU += st.pct
		case !c.at.IsZero() && gap > 0:
			if prev, ok := c.cpu[pid]; ok && st.cpu >= prev {
				r.measured = true
				r.CPU += 100 * (st.cpu - prev).Seconds() / gap
			}
		}
	}
	rows := make([]usageRow, 0, len(byPane))
	for _, r := range byPane {
		rows = append(rows, *r)
	}
	c.at, c.cpu, c.rows = now, cpu, rows
	return rows
}
