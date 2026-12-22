package app

import (
	"strconv"
	"time"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui"
	"tuios.dev/ui/chart"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "monitor", Order: -90, New: newMonitorDemo, App: true, Icon: 0xf0e4, Label: "System monitor"})
}

const (
	monCores   = 12
	monHistory = 120
	monIdle    = 2 * time.Minute
)

type proc struct {
	name, user      string
	pid, threads    int
	pidS, threadsS  string
	seed            float64
	cpu, mem        float64
	cpuS, memS      string
}

var monProcs = []proc{
	{name: "tuios-daemon", user: "you", pid: 2211, threads: 18, seed: 1},
	{name: "claude", user: "you", pid: 4812, threads: 24, seed: 2},
	{name: "go build", user: "you", pid: 9930, threads: 16, seed: 3},
	{name: "gopls", user: "you", pid: 3120, threads: 21, seed: 4},
	{name: "postgres", user: "db", pid: 812, threads: 9, seed: 5},
	{name: "firefox", user: "you", pid: 5530, threads: 88, seed: 6},
	{name: "kworker/3:2", user: "root", pid: 47, threads: 1, seed: 7},
	{name: "pipewire", user: "you", pid: 1290, threads: 4, seed: 8},
	{name: "sshd", user: "root", pid: 690, threads: 1, seed: 9},
	{name: "docker", user: "root", pid: 1022, threads: 31, seed: 10},
	{name: "node", user: "you", pid: 7741, threads: 12, seed: 11},
	{name: "systemd", user: "root", pid: 1, threads: 1, seed: 12},
}

type monKey struct {
	chartKey
	hover, ver int
}

type monitorDemo struct {
	ver              int
	cpuKey, netKey   monKey
	memKey           monKey
	readoutHover     int
	readoutVer       int
	readoutTitle     string
	tick             ticker
	live             bool
	lastInput        time.Time
	cores            [monCores][]float64
	user, sys        []float64
	total            []float64
	rx, tx           []float64
	mem, cache       float64
	procs            []proc
	table            kit.Table[*proc]
	rows, cols       []cell.Rect
	top              []cell.Rect
	colItems         [3]layout.Item
	rowItems         [2]layout.Item
	cpuSeries        [2]plot.Series
	ml               markedLine
	net              *plot.Grid
	memSpan          [3]*plot.Grid
	swatch           [3]*plot.Grid
	hover            int
	cpuAt            cell.Rect
	labels           []string
	agoLabels        []string
	pct              [monCores]string
	stat             [4]string
	pauseAt          cell.Rect
	readout          [2]chart.ReadoutRow
	t                float64
}

var pctTable = func() [101]string {
	var a [101]string
	for i := range a {
		a[i] = strconv.Itoa(i) + "%"
	}
	return a
}()

func newMonitorDemo() Demo {
	d := &monitorDemo{live: true, hover: -1, readoutHover: -1}
	d.tick.every = 250 * time.Millisecond
	for i := range d.cores {
		d.cores[i] = make([]float64, 40)
	}
	d.user = make([]float64, monHistory)
	d.sys = make([]float64, monHistory)
	d.total = make([]float64, monHistory)
	d.rx = make([]float64, 200)
	d.tx = make([]float64, 200)
	d.labels = make([]string, monHistory)
	d.agoLabels = make([]string, monHistory)
	for i := range d.labels {
		d.labels[i] = strconv.Itoa(monHistory-i) + "s"
		d.agoLabels[i] = d.labels[i] + " ago"
	}
	d.cpuSeries = [2]plot.Series{
		{Name: "total", Values: d.total, Role: plot.Series2},
		{Name: "system", Values: d.sys, Role: plot.Series6},
	}
	for i, role := range [...]plot.Role{plot.Series1, plot.Series3, plot.Track} {
		g := (&plot.Grid{}).Reset(1, 1)
		g.Text(0, 0, "■", role, false)
		d.swatch[i] = g
	}
	d.procs = append([]proc(nil), monProcs...)
	for i := range d.procs {
		d.procs[i].pidS = strconv.Itoa(d.procs[i].pid)
		d.procs[i].threadsS = strconv.Itoa(d.procs[i].threads)
	}
	d.table = kit.Table[*proc]{
		ID:  hit.Key("gallery.monitor.procs"),
		Len: func() int { return len(d.procs) },
		Row: func(i int) *proc { return &d.procs[i] },
		Columns: []kit.Column[*proc]{
			{Title: "Process", Min: 12, Grow: 1, Text: func(p *proc) string { return p.name }, Compare: func(a, b *proc) int { return cmpStr(a.name, b.name) }},
			{Title: "PID", Width: 6, Text: func(p *proc) string { return p.pidS }, Compare: func(a, b *proc) int { return a.pid - b.pid }, Priority: 1},
			{Title: "User", Width: 6, Text: func(p *proc) string { return p.user }, Priority: 2},
			{Title: "CPU", Width: 7, Text: func(p *proc) string { return p.cpuS }, Compare: func(a, b *proc) int { return cmpF(a.cpu, b.cpu) }},
			{Title: "Memory", Width: 9, Text: func(p *proc) string { return p.memS }, Compare: func(a, b *proc) int { return cmpF(a.mem, b.mem) }},
			{Title: "Threads", Width: 8, Text: func(p *proc) string { return p.threadsS }, Priority: 3},
		},
		Sort: 4, Desc: true,
	}
	for range 200 {
		d.step()
	}
	return d
}

func cmpStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (d *monitorDemo) step() {
	d.ver++
	d.t += 0.25
	t := d.t
	total := 0.0
	for i := range d.cores {
		v := wave(float64(i)*0.77, t*(0.8+float64(i%4)*0.15))
		v = v * v * 1.25
		if i%5 == 0 {
			v = min(v+0.2*wave(9, t*2), 1)
		}
		v = min(v, 1)
		push(d.cores[i], v)
		total += v
		d.pct[i] = pctTable[min(max(int(v*100+0.5), 0), 100)]
	}
	total /= monCores
	push(d.user, total*100*0.78)
	push(d.sys, total*100*0.22)
	push(d.total, total*100)
	push(d.rx, 2+40*wave(21, t*0.9)*wave(22, t*0.3))
	push(d.tx, 1+12*wave(23, t*1.1)*wave(24, t*0.4))
	d.mem = 0.42 + 0.18*wave(30, t*0.2)
	d.cache = 0.18 + 0.06*wave(31, t*0.15)
	for i := range d.procs {
		p := &d.procs[i]
		p.cpu = 80 * wave(p.seed*1.3, t*(0.5+p.seed*0.05)) * wave(p.seed, t*0.2) / (1 + p.seed*0.2)
		p.mem = 40 + 2200*wave(p.seed*2.1, t*0.05)/(p.seed*0.6+0.5)
		p.cpuS = strconv.FormatFloat(p.cpu, 'f', 1, 64) + "%"
		p.memS = strconv.Itoa(int(p.mem)) + " MB"
	}
	d.table.Resort()
	d.stat[0] = pctTable[min(max(int(total*100+0.5), 0), 100)]
	d.stat[1] = strconv.FormatFloat((d.mem)*32, 'f', 1, 64) + " GB"
	d.stat[2] = strconv.FormatFloat(d.rx[len(d.rx)-1], 'f', 1, 64) + " MB/s"
	d.stat[3] = strconv.FormatFloat(d.tx[len(d.tx)-1], 'f', 1, 64) + " MB/s"
}

func (d *monitorDemo) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent, ui.MouseEvent:
		d.lastInput = time.Time{}
	case ui.BlurEvent:
		d.live = false
		return ui.Action{}
	case ui.FocusEvent:
		d.live = true
		return ui.Action{}
	}
	if ev.Is("space") || (ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && inRect(d.pauseAt, ev.Mouse.X, ev.Mouse.Y)) {
		d.live = !d.live
		return ui.Action{Kind: ui.Handled}
	}
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Motion {
		next := -1
		p := d.cpuAt
		if inRect(p, ev.Mouse.X, ev.Mouse.Y) {
			if i, ok := d.ml.index(ev.Mouse.X - p.X); ok {
				next = i
			}
		}
		if next != d.hover {
			d.hover = next
			return ui.Action{Kind: ui.Handled}
		}
	}
	if a := d.table.Update(ev); a.Used() {
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (d *monitorDemo) Draw(f *ui.Frame, r cell.Rect) {
	if d.lastInput.IsZero() {
		d.lastInput = f.Now
	}
	if d.live && f.Now.Sub(d.lastInput) > monIdle {
		d.live = false
	}
	if n := d.tick.advance(f.Now, monHistory); d.live {
		for range n {
			d.step()
		}
		f.Wake(d.tick.next(f.Now))
	}
	in := layout.Inset(r, 1, 2, 0, 2)
	if in.H < 6 || in.W < 30 {
		return
	}
	d.drawStats(f, cell.Rect{X: in.X, Y: in.Y, W: in.W, H: 4})
	body := cell.Rect{X: in.X, Y: in.Y + 6, W: in.W, H: in.H - 6}
	if body.H < 6 {
		return
	}
	lw := min(max(body.W*2/5, 36), body.W)
	left := cell.Rect{X: body.X, Y: body.Y, W: lw, H: body.H}
	right := cell.Rect{X: body.X + lw + 2, Y: body.Y, W: body.W - lw - 2, H: body.H}
	d.colItems = [3]layout.Item{
		{Min: monCores + 3, Max: monCores + 3, Priority: 3},
		{Min: 6, Max: 6, Priority: 1},
		{Min: 6, Grow: 1, Priority: 2},
	}
	d.cols = layout.Column(left, 2, d.colItems[:], d.cols)
	d.drawCores(f, d.cols[0])
	d.drawMemory(f, d.cols[1])
	d.drawNet(f, d.cols[2])
	if right.W < 30 {
		return
	}
	d.rowItems = [2]layout.Item{
		{Min: 8, Grow: 1, Priority: 2},
		{Min: len(d.procs) + 5, Max: len(d.procs) + 5, Priority: 1},
	}
	d.rows = layout.Column(right, 2, d.rowItems[:], d.rows)
	d.drawCPU(f, d.rows[0])
	d.drawProcs(f, d.rows[1])
}

func (d *monitorDemo) drawNet(f *ui.Frame, r cell.Rect) {
	in, prev := chartCard(f, r, "Network", "down and up")
	defer f.Restore(prev)
	if in.H < 2 {
		return
	}
	if key := (monKey{chartKey{in.W, in.H, chart.Mode(f)}, 0, d.ver}); key != d.netKey || d.net == nil {
		d.netKey = key
		d.net = plot.Mirror{Up: plot.Series{Name: "down", Values: d.rx, Role: plot.Series3}, Down: plot.Series{Name: "up", Values: d.tx, Role: plot.Series4}}.DrawTo(d.net, in.W, in.H, chart.Mode(f))
	}
	chart.Draw(f, in.X, in.Y, d.net)
}

var monStatNames = [4]string{"CPU", "Memory", "Download", "Upload"}

func (d *monitorDemo) drawStats(f *ui.Frame, r cell.Rect) {
	d.top = layout.Grid(r, 2, 24, 4, d.top)
	series := [4][]float64{d.user, nil, d.rx, d.tx}
	tones := [4]ui.Tone{ui.Info, ui.Accent, ui.Success, ui.Warning}
	for i, c := range d.top {
		c.H = r.H
		prev := kit.Card(f, c, token.Surface)
		f.Text(c.X+2, c.Y+1, monStatNames[i], f.Style(ui.TextMuted, 0), c.W-4)
		f.TextR(c.X+c.W-2, c.Y+1, d.stat[i], f.Style(ui.TextStrong, 0))
		if i == 1 {
			kit.Progress(f, c.X+2, c.Y+2, c.W-4, d.mem, ui.Accent)
		} else {
			chart.Sparkline(f, c.X+2, c.Y+2, c.W-4, series[i], tones[i])
		}
		f.Restore(prev)
	}
}

func (d *monitorDemo) drawCores(f *ui.Frame, r cell.Rect) {
	in, prev := chartCard(f, r, "Cores", "last 10 seconds")
	defer f.Restore(prev)
	for i := range d.cores {
		y := in.Y + i
		if y >= in.Y+in.H {
			break
		}
		v := d.cores[i][len(d.cores[i])-1]
		tone := ui.Success
		switch {
		case v > 0.85:
			tone = ui.Danger
		case v > 0.6:
			tone = ui.Warning
		}
		f.Text(in.X, y, coreName(i), f.Style(ui.TextFaint, 0), 4)
		bw := max((in.W-10)/2, 4)
		kit.Progress(f, in.X+4, y, bw, v, tone)
		f.TextR(in.X+4+bw+5, y, d.pct[i], f.Style(ui.TextInk, 0))
		if sw := in.X + in.W - (in.X + bw + 11); sw > 4 {
			chart.Sparkline(f, in.X+bw+11, y, sw, d.cores[i], ui.Info)
		}
	}
}

var coreNames = [...]string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15"}

func coreName(i int) string { return coreNames[i%len(coreNames)] }

func (d *monitorDemo) drawMemory(f *ui.Frame, r cell.Rect) {
	in, prev := chartCard(f, r, "Memory", "32 GB")
	defer f.Restore(prev)
	used, cache := d.mem, d.cache
	m := chart.Mode(f)
	if key := (monKey{chartKey{in.W, 1, m}, 0, d.ver}); key != d.memKey || d.memSpan[0] == nil {
		d.memKey = key
		spans := [3]struct {
			a, b float64
			role plot.Role
		}{{0, 1, plot.Track}, {0, used, plot.Series1}, {used, used + cache, plot.Series3}}
		for i, s := range spans {
			d.memSpan[i] = plot.Span{Start: s.a, End: s.b, Min: 0, Max: 1, Role: s.role}.DrawTo(d.memSpan[i], in.W, m)
		}
	}
	for i := range d.memSpan {
		chart.Draw(f, in.X, in.Y, d.memSpan[i])
	}
	if in.H < 3 {
		return
	}
	x := in.X
	for i, l := range [...]string{"Used", "Cache", "Free"} {
		chart.Draw(f, x, in.Y+2, d.swatch[i])
		x += 2 + f.Text(x+2, in.Y+2, l, f.Style(ui.TextMuted, 0), 10) + 3
	}
}

func (d *monitorDemo) drawCPU(f *ui.Frame, r cell.Rect) {
	note := "live, 4 a second"
	if !d.live {
		note = "paused"
	}
	in, prev := chartCard(f, r, "CPU", "")
	defer f.Restore(prev)
	bw := kit.ButtonKeyWidth("space", note)
	d.pauseAt = cell.Rect{X: r.X + r.W - 2 - bw, Y: r.Y, W: bw, H: 1}
	var st token.State
	if f.Hovered(hit.Key("gallery.monitor.pause")) {
		st = token.Hover
	}
	kit.ButtonKey(f, d.pauseAt.X, d.pauseAt.Y, "space", note, kit.Ghost, st)
	f.Region(hit.Region{Rect: d.pauseAt, ID: hit.Key("gallery.monitor.pause"), Kind: hit.Button, Cursor: hit.CursorPointer})
	if in.H < 3 {
		return
	}
	m := chart.Mode(f)
	d.cpuAt = in
	if key := (monKey{chartKey{in.W, in.H, m}, 0, d.ver}); key != d.cpuKey || d.ml.base == nil {
		d.cpuKey = key
		line := plot.Line{Fill: true, Fade: true, Axis: in.W >= 24 && in.H >= 5, Labels: d.labels, Max: 100, Series: d.cpuSeries[:]}
		d.ml.sync(line, in.W, in.H, m)
	}
	d.ml.draw(f, in.X, in.Y, d.hover, d.hover >= 0)
	x, ok := d.ml.column(d.hover)
	if !ok || d.hover < 0 || in.H < 8 {
		return
	}
	i := d.hover
	if d.readoutHover != i || d.readoutVer != d.ver {
		d.readoutHover, d.readoutVer = i, d.ver
		d.readoutTitle = d.agoLabels[i]
		d.readout = [2]chart.ReadoutRow{
			{Role: plot.Series2, Label: "Total", Value: pctText(d.total[i])},
			{Role: plot.Series6, Label: "System", Value: pctText(d.sys[i])},
		}
	}
	w, h := chart.ReadoutSize(d.readoutTitle, d.readout[:])
	rx := in.X + x - w - 1
	if rx < in.X {
		rx = in.X + x + 2
	}
	if rx+w <= in.X+in.W {
		chart.Readout(f, cell.Rect{X: rx, Y: in.Y + 1, W: w, H: h}, d.readoutTitle, d.readout[:])
	}
}

func pctText(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) + "%" }

func (d *monitorDemo) drawProcs(f *ui.Frame, r cell.Rect) {
	in, prev := chartCard(f, r, "Processes", "click a head to sort")
	defer f.Restore(prev)
	d.table.Focused = true
	d.table.Draw(f, in)
}
