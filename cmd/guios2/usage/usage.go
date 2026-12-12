// Package usage shows what the machine and the panes of the open session
// use: load, memory, and the CPU and memory of each pane. It reads the
// daemon only while it shows, and less often while nothing changes.
package usage

import (
	"math"
	"strconv"
	"sync/atomic"
	"time"
)

const (
	history = 60
	gap     = time.Second
	maxGap  = time.Minute
	quiet   = 3
	busyCPU = 2.0
)

// Reply is what the daemon's pane-usage verb answers.
type Reply struct {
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

type series []float32

func (s series) push(v float32) series {
	if len(s) >= history {
		s = append(s[:0:0], s[len(s)-history+1:]...)
	}
	return append(s, v)
}

type pane struct {
	cpu    series
	cpuNow float64
	rss    int64
	procs  int
}

// View is one reading, with the history of the readings before it.
type View struct {
	supported bool
	panes     map[string]*pane
	cores     int
	load1     float64
	memPct    float64
	loadOK    bool
	load, mem series
}

func paneKey(session, window string) string { return session + "\x00" + window }

func next(r *Reply, last *View) *View {
	v := &View{supported: r.Supported, panes: make(map[string]*pane, len(r.Panes)),
		cores: r.Machine.Cores, load1: r.Machine.Load1, memPct: r.Machine.MemPct, loadOK: r.Machine.LoadOK}
	if last != nil {
		v.load, v.mem = last.load, last.mem
	}
	if v.loadOK && v.cores > 0 {
		v.load = v.load.push(float32(loadPct(v)))
	}
	v.mem = v.mem.push(float32(math.Round(v.memPct)))
	for _, p := range r.Panes {
		k := paneKey(p.Session, p.Window)
		pu := &pane{cpuNow: p.CPU, rss: p.RSS, procs: p.Procs}
		if last != nil {
			if old := last.panes[k]; old != nil {
				pu.cpu = old.cpu
			}
		}
		pu.cpu = pu.cpu.push(float32(math.Round(p.CPU*10) / 10))
		v.panes[k] = pu
	}
	return v
}

func changed(last, v *View) (draw, busy bool) {
	if last == nil || last.supported != v.supported || len(last.panes) != len(v.panes) {
		return true, true
	}
	for _, p := range v.panes {
		if p.cpuNow >= busyCPU {
			busy = true
		}
	}
	for k, p := range v.panes {
		o := last.panes[k]
		if o == nil || o.procs != p.procs {
			return true, true
		}
		if cpuText(o.cpuNow) != cpuText(p.cpuNow) && max(o.cpuNow, p.cpuNow) >= busyCPU || bytesText(o.rss) != bytesText(p.rss) {
			return true, busy
		}
	}
	d := loadPct(last) - loadPct(v)
	if d >= 2 || d <= -2 || math.Round(last.memPct) != math.Round(v.memPct) {
		return true, busy
	}
	return false, busy
}

func loadPct(v *View) int { return int(math.Round(100 * v.load1 / float64(max(v.cores, 1)))) }

func cpuText(pct float64) string {
	if pct < 9.95 {
		return trimZero(math.Round(pct*10)/10) + "%"
	}
	return strconv.Itoa(int(math.Round(pct))) + "%"
}

func bytesText(b int64) string {
	const k = 1024
	switch {
	case b >= k*k*k:
		return trimZero(math.Round(float64(b)/(k*k*k)*10)/10) + " GB"
	case b >= k*k:
		return strconv.Itoa(int(math.Round(float64(b)/(k*k)))) + " MB"
	default:
		return strconv.Itoa(int(math.Round(float64(b)/k))) + " KB"
	}
}

func trimZero(v float64) string {
	i := int(v)
	d := int(math.Round((v - float64(i)) * 10))
	if d == 10 {
		i, d = i+1, 0
	}
	if d == 0 {
		return strconv.Itoa(i)
	}
	return strconv.Itoa(i) + "." + strconv.Itoa(d)
}

type sampler struct {
	want    atomic.Bool
	running atomic.Bool
	wake    chan struct{}
}

func (u *Usage) sync(want bool) {
	was := u.s.want.Swap(want)
	switch {
	case want && u.s.running.CompareAndSwap(false, true):
		go u.loop()
	case want && !was:
		select {
		case u.s.wake <- struct{}{}:
		default:
		}
	}
}

func (u *Usage) loop() {
	defer u.s.running.Store(false)
	var last, drawn *View
	wait, still := gap, 0
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-u.s.wake:
			wait, still = gap, 0
			t.Stop()
		}
		if !u.s.want.Load() {
			return
		}
		var r Reply
		if err := u.d.Read(&r); err != nil {
			t.Reset(maxGap)
			continue
		}
		v := next(&r, last)
		draw, busy := changed(drawn, v)
		if draw {
			drawn = v
			u.d.Post(func() { u.view.Set(v) })
		}
		if busy {
			still = 0
		} else {
			still++
		}
		last = v
		if still >= quiet {
			wait = min(wait*2, maxGap)
		} else {
			wait = gap
		}
		t.Reset(wait)
	}
}
