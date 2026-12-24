package main

import (
	"math"
	"slices"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

const (
	usageHistory    = 60
	usageGap        = time.Second
	usageMaxGap     = time.Minute
	usageQuiet      = 3
	usageHostsEvery = 15 * time.Second
	usageBusyCPU    = 2.0
)

type series []float32

func (s series) push(v float32) series {
	if len(s) >= usageHistory {
		s = append(s[:0:0], s[len(s)-usageHistory+1:]...)
	}
	return append(s, v)
}

type paneUsage struct {
	cpu, mem series
	cpuNow   float64
	rss      int64
	procs    int
}

type hostLoad struct {
	name          string
	cores         int
	load1, memPct float64
	ok, connected bool
	working       int
}

type usageView struct {
	supported bool
	at        time.Time
	panes     map[string]*paneUsage
	cores     int
	load1     float64
	memPct    float64
	loadOK    bool
	load, mem series
	hosts     []hostLoad
}

func usageKey(session, window string) string { return session + "\x00" + window }

type usageSampler struct {
	want    atomic.Bool
	running atomic.Bool
	wake    chan struct{}
	cl      atomic.Pointer[client.Client]
	linked  atomic.Bool
}

func (a *App) usageWanted() bool { return a.usageOpen || a.ck.open && len(a.ck.agents) > 0 }

func (a *App) syncUsage() {
	want := a.usageWanted()
	was := a.sampler.want.Swap(want)
	a.sampler.cl.Store(a.cockpitClient())
	a.sampler.linked.Store(len(a.hosts) > 1)
	if a.sampler.wake == nil {
		a.sampler.wake = make(chan struct{}, 1)
	}
	switch {
	case want && a.sampler.running.CompareAndSwap(false, true):
		go a.usageLoop(a.sampler.wake)
	case want && !was:
		a.nudgeUsage()
	}
}

func (a *App) nudgeUsage() {
	if w := a.sampler.wake; w != nil {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

func (a *App) usageLoop(wake chan struct{}) {
	defer a.sampler.running.Store(false)
	var last, drawn *usageView
	gap, quiet := usageGap, 0
	var hostsAt time.Time
	var hosts []hostLoad
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
		case <-wake:
			gap, quiet = usageGap, 0
			timer.Stop()
		}
		if !a.sampler.want.Load() {
			return
		}
		cl := a.sampler.cl.Load()
		if cl == nil {
			timer.Reset(usageMaxGap)
			continue
		}
		switch {
		case !a.sampler.linked.Load():
			hosts = nil
		case time.Since(hostsAt) >= usageHostsEvery:
			hostsAt, hosts = time.Now(), readHostLoads(cl)
		}
		next := readUsage(cl, last, hosts)
		if next != nil {
			draw, busy := usageChanged(drawn, next)
			if draw {
				v := next
				drawn = next
				a.update(func() { a.usage = v })
			}
			if busy {
				quiet = 0
			} else {
				quiet++
			}
			last = next
		}
		if quiet >= usageQuiet {
			gap = min(gap*2, usageMaxGap)
		} else {
			gap = usageGap
		}
		timer.Reset(gap)
	}
}

type paneUsageReply struct {
	Supported bool `json:"supported"`
	Panes     []struct {
		Session string  `json:"session"`
		Window  string  `json:"window"`
		CPU     float64 `json:"cpu_pct"`
		RSS     int64   `json:"rss"`
		Procs   int     `json:"procs"`
	} `json:"panes"`
	Machine struct {
		Cores  int     `json:"cores"`
		Load1  float64 `json:"load1"`
		MemPct float64 `json:"mem_pct"`
		LoadOK bool    `json:"load_ok"`
	} `json:"machine"`
}

func readUsage(cl *client.Client, last *usageView, hosts []hostLoad) *usageView {
	var r paneUsageReply
	if err := cl.VerbInto("pane-usage", nil, false, &r); err != nil {
		return nil
	}
	v := &usageView{
		supported: r.Supported, at: time.Now(), panes: make(map[string]*paneUsage, len(r.Panes)),
		cores: r.Machine.Cores, load1: r.Machine.Load1, memPct: r.Machine.MemPct, loadOK: r.Machine.LoadOK,
		hosts: hosts,
	}
	if last != nil {
		v.load, v.mem = last.load, last.mem
	}
	if v.loadOK && v.cores > 0 {
		v.load = v.load.push(float32(loadPct(v)))
	}
	if v.memPct > 0 {
		v.mem = v.mem.push(float32(math.Round(v.memPct)))
	} else {
		v.mem = nil
	}
	for _, p := range r.Panes {
		k := usageKey(p.Session, p.Window)
		pu := &paneUsage{cpuNow: p.CPU, rss: p.RSS, procs: p.Procs}
		if last != nil {
			if old := last.panes[k]; old != nil {
				pu.cpu, pu.mem = old.cpu, old.mem
			}
		}
		pu.cpu = pu.cpu.push(float32(math.Round(p.CPU*10) / 10))
		pu.mem = pu.mem.push(float32(p.RSS >> 20))
		v.panes[k] = pu
	}
	return v
}

func readHostLoads(cl *client.Client) []hostLoad {
	var r struct {
		Hosts []struct {
			Host    string  `json:"host"`
			Status  string  `json:"status"`
			Cores   int     `json:"cores"`
			Load1   float64 `json:"load1"`
			MemPct  float64 `json:"mem_pct"`
			LoadOK  *bool   `json:"load_ok"`
			Working int     `json:"agents_working"`
		} `json:"hosts"`
	}
	if cl.VerbInto("list-hosts", nil, false, &r) != nil {
		return nil
	}
	out := make([]hostLoad, 0, len(r.Hosts))
	for _, h := range r.Hosts {
		ok := h.Cores > 0 && (h.LoadOK == nil || *h.LoadOK)
		out = append(out, hostLoad{name: h.Host, cores: h.Cores, load1: h.Load1, memPct: h.MemPct, ok: ok,
			connected: h.Status == "connected", working: h.Working})
	}
	return out
}

func usageChanged(last, next *usageView) (draw, busy bool) {
	if last == nil || last.supported != next.supported || (last.memPct > 0) != (next.memPct > 0) || len(last.panes) != len(next.panes) {
		return true, true
	}
	for _, p := range next.panes {
		if p.cpuNow >= usageBusyCPU {
			busy = true
		}
	}
	for k, p := range next.panes {
		o := last.panes[k]
		if o == nil || o.procs != p.procs {
			return true, true
		}
		if cpuText(o.cpuNow) != cpuText(p.cpuNow) && max(o.cpuNow, p.cpuNow) >= usageBusyCPU || bytesText(o.rss) != bytesText(p.rss) {
			return true, busy
		}
	}
	if iabs(loadPct(last)-loadPct(next)) >= 2 || math.Round(last.memPct) != math.Round(next.memPct) || !slices.Equal(last.hosts, next.hosts) {
		return true, busy
	}
	return false, busy
}

func iabs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func loadPct(v *usageView) int {
	return int(math.Round(100 * v.load1 / float64(max(v.cores, 1))))
}

func cpuText(pct float64) string {
	if pct < 9.95 {
		return trimZero(math.Round(pct*10)/10) + "%"
	}
	return itoa(int(math.Round(pct))) + "%"
}

func bytesText(b int64) string {
	const k = 1024
	switch {
	case b >= k*k*k:
		return trimZero(math.Round(float64(b)/(k*k*k)*10)/10) + " GB"
	case b >= k*k:
		return itoa(int(math.Round(float64(b)/(k*k)))) + " MB"
	default:
		return itoa(int(math.Round(float64(b)/k))) + " KB"
	}
}

func trimZero(v float64) string {
	i := int(v)
	d := int(math.Round((v - float64(i)) * 10))
	if d == 10 {
		i, d = i+1, 0
	}
	if d == 0 {
		return itoa(i)
	}
	return itoa(i) + "." + itoa(d)
}
