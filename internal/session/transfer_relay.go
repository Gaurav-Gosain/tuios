package session

import (
	"context"
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

const (
	slowCopyRate     = 10 << 20
	slowCopyFor      = 3 * time.Second
	slowCopyAskEvery = 30 * time.Second
	routeAskBudget   = 1500 * time.Millisecond
)

// TransferRelay is a Tailscale relay on the path of a slow copy.
type TransferRelay struct {
	// Host is the machine whose path goes through the relay.
	Host string `json:"host"`
	// Via is relay or peer_relay.
	Via string `json:"via"`
}

func slowCopyLimit(rateLimit int64) float64 {
	if n, err := strconv.ParseInt(testknob.String("copy_slow_rate"), 10, 64); err == nil && n > 0 {
		return float64(n)
	}
	if rateLimit > 0 {
		return min(slowCopyRate, 0.7*float64(rateLimit))
	}
	return slowCopyRate
}

func (m *transferManager) checkSlow(j *transferJob, now time.Time) {
	if j.src.Host == "" && j.dst.Host == "" || m.d == nil || m.d.federation == nil {
		return
	}
	limit := slowCopyLimit(j.opts.RateLimit)
	j.mu.Lock()
	rate := j.rateLocked()
	known := j.state == transferRunning && rate > 0 && len(j.samples) > 0 && now.Sub(j.samples[0].at) >= slowCopyFor
	if known && rate >= 1.5*limit {
		j.relay = nil
	}
	if !known || rate >= limit || now.Sub(j.relayAsked) < slowCopyAskEvery {
		j.mu.Unlock()
		return
	}
	j.relayAsked = now
	j.mu.Unlock()
	m.d.goTracked(func() { m.askRelay(j) })
}

func (m *transferManager) askRelay(j *transferJob) {
	ctx, cancel := context.WithTimeout(m.d.ctx, 2*slowCopyFor)
	defer cancel()
	m.d.federation.AskRoutes(ctx)
	var found *TransferRelay
	for _, host := range []string{j.src.Host, j.dst.Host} {
		if host == "" || found != nil {
			continue
		}
		if r := m.d.federation.Route(host); r.Relayed() {
			found = &TransferRelay{Host: host, Via: r.Via}
		}
	}
	j.mu.Lock()
	changed := !transferEnded(j.state) && (found == nil) != (j.relay == nil)
	if !transferEnded(j.state) {
		j.relay = found
	}
	j.mu.Unlock()
	if changed {
		m.publish(EventTransferProgress, "progress", j)
	}
}

func (d *Daemon) tailnetSocket() (string, bool) {
	if d.configPath == "" {
		return "", true
	}
	ts, err := config.TailscaleInFile(d.configPath)
	if err != nil {
		return "", true
	}
	return ts.TailnetOptions().Socket, ts.TailscaleEnabled()
}
