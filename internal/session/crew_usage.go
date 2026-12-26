package session

import "time"

// CrewSample measures the whole pane. A CPU value of 100 means one busy core.
// Linux needs a second reading before it can give the rate.
type CrewSample struct {
	Window string   `json:"window_id"`
	At     int64    `json:"at"`
	Memory int64    `json:"memory_bytes"`
	CPU    *float64 `json:"cpu_pct,omitempty"`
}

type crewMeter struct {
	usageCache
	history map[string][]CrewSample
}

func (d *Daemon) crewSamples(agents []CrewAgent) []CrewSample {
	if !usageSupported || len(agents) == 0 {
		return nil
	}
	c := &d.crewMeter
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if now.Sub(c.at) >= crewInterval {
		roots := d.paneRoots()
		owner, stats := crewProcUsage(roots)
		c.record(now, roots, owner, stats)
	}
	var out []CrewSample
	for _, a := range agents {
		out = append(out, c.history[a.Window]...)
	}
	return out
}

func (c *crewMeter) record(now time.Time, roots, owner map[int]paneProc, stats map[int]*procStat) {
	if now.Sub(c.at) > 3*crewInterval {
		c.cpu = nil
	}
	rows := c.sumUsage(now, roots, owner, stats)
	next := make(map[string][]CrewSample, len(rows))
	for _, r := range rows {
		if r.Procs == 0 {
			continue
		}
		p := CrewSample{Window: r.Window, At: now.UnixNano(), Memory: r.RSS}
		if r.measured {
			cpu := r.CPU
			p.CPU = &cpu
		}
		h := c.history[r.Window]
		for len(h) > 0 && p.At-h[0].At > int64(3*time.Minute) {
			h = h[1:]
		}
		if n := len(h); n >= 2 && h[n-1].At-h[n-2].At < int64(10*time.Second) {
			h = h[:n-1]
		}
		next[r.Window] = append(h, p)
	}
	c.history = next
}
