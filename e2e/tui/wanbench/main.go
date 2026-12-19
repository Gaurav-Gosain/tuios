//go:build linux

// Command wanbench compares tuios connect with ssh, mosh and Eternal
// Terminal on an emulated wide area link. run.sh in this folder builds the
// link and runs every client on every link profile.
//
//	wanbench link -ns PATH -delay 25ms -jitter 0 -loss 0 -rate 10e6 -stats FILE
//	    joins this network namespace to the one at PATH with two tun
//	    devices, 10.9.0.1 here and 10.9.0.2 there. It moves the packets in
//	    user space with a one-way delay, uniform jitter, random loss and a
//	    rate limit with a 100 ms drop-tail queue, in each direction. Packets
//	    stay in order. SIGUSR1 drops every packet for -outage. It writes its
//	    counters to FILE.
//
//	wanbench run -name NAME -stats FILE -out FILE -ns PATH ... -- ARGV...
//	    starts ARGV in a 100x30 terminal and measures one client: time to
//	    the first screen, keystroke to screen, keys and output during a
//	    paced flood, recovery after a link outage, and CPU.
//
//	wanbench flood -rate BYTES -dur DURATION
//	    is the program that the run phase starts in the far pane. It writes
//	    paced output into a scroll region and shows each key it reads on the
//	    last row.
//
//	wanbench report DIR...
//	    prints a Markdown table of the results in each DIR.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		log.Fatal("usage: wanbench link|run|flood|report ...")
	}
	switch os.Args[1] {
	case "time":
		timeMain(os.Args[2:])
	case "link":
		linkMain(os.Args[2:])
	case "run":
		runMain(os.Args[2:])
	case "flood":
		floodMain(os.Args[2:])
	case "report":
		reportMain(os.Args[2:])
	default:
		log.Fatalf("unknown command %q", os.Args[1])
	}
}

type Stats struct {
	UpBytes, DownBytes     int64
	UpPackets, DownPackets int64
	UpDrops, DownDrops     int64
}

func (s Stats) minus(o Stats) Stats {
	return Stats{s.UpBytes - o.UpBytes, s.DownBytes - o.DownBytes, s.UpPackets - o.UpPackets, s.DownPackets - o.DownPackets, s.UpDrops - o.UpDrops, s.DownDrops - o.DownDrops}
}

func openTun(name string) (*os.File, error) {
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	ifr, err := unix.NewIfreq(name)
	if err != nil {
		return nil, err
	}
	ifr.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, ifr); err != nil {
		return nil, fmt.Errorf("TUNSETIFF %s: %w", name, err)
	}
	return os.NewFile(uintptr(fd), name), nil
}

func linkMain(args []string) {
	fs := flag.NewFlagSet("link", flag.ExitOnError)
	ns := fs.String("ns", "", "path of the network namespace of the far side")
	delay := fs.Duration("delay", 25*time.Millisecond, "one-way delay")
	jitter := fs.Duration("jitter", 0, "uniform jitter added to the one-way delay, from -jitter to +jitter")
	loss := fs.Float64("loss", 0, "chance of a packet loss, each direction")
	rate := fs.Float64("rate", 0, "rate limit in bits per second, each direction; 0 for none")
	queue := fs.Duration("queue", 100*time.Millisecond, "drop-tail queue at the rate limit")
	outage := fs.Duration("outage", 10*time.Second, "length of the outage that SIGUSR1 starts")
	statsPath := fs.String("stats", "", "file for the counters")
	noUDP := fs.Bool("no-udp", false, "drop every UDP packet, so TRP falls back to TCP")
	_ = fs.Parse(args)

	runtime.LockOSThread()
	a, err := openTun("wana")
	if err != nil {
		log.Fatal(err)
	}
	self, err := os.Open("/proc/thread-self/ns/net")
	if err != nil {
		log.Fatal(err)
	}
	far, err := os.Open(*ns)
	if err != nil {
		log.Fatal(err)
	}
	if err := unix.Setns(int(far.Fd()), unix.CLONE_NEWNET); err != nil {
		log.Fatalf("setns: %v", err)
	}
	b, err := openTun("wanb")
	if err != nil {
		log.Fatal(err)
	}
	if err := unix.Setns(int(self.Fd()), unix.CLONE_NEWNET); err != nil {
		log.Fatalf("setns back: %v", err)
	}
	runtime.UnlockOSThread()
	for _, c := range [][]string{
		{"ip", "addr", "add", "10.9.0.1/24", "dev", "wana"},
		{"ip", "link", "set", "wana", "up", "txqueuelen", "10000"},
		{"nsenter", "--net=" + *ns, "ip", "link", "set", "lo", "up"},
		{"nsenter", "--net=" + *ns, "ip", "addr", "add", "10.9.0.2/24", "dev", "wanb"},
		{"nsenter", "--net=" + *ns, "ip", "link", "set", "wanb", "up", "txqueuelen", "10000"},
	} {
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			log.Fatalf("%v: %v: %s", c, err, out)
		}
	}
	var st struct {
		bytes, pkts, drops [2]atomic.Int64
	}
	var downUntil atomic.Int64
	down := func(t time.Time) bool { return t.UnixNano() < downUntil.Load() }
	dir := func(d int, from, to *os.File) {
		type pkt struct {
			b  []byte
			at time.Time
		}
		line := make(chan pkt, 1<<16)
		go func() {
			for p := range line {
				if w := time.Until(p.at); w > time.Millisecond {
					time.Sleep(w)
				}
				if down(time.Now()) {
					st.drops[d].Add(1)
					continue
				}
				if _, err := to.Write(p.b); err == nil {
					st.bytes[d].Add(int64(len(p.b)))
					st.pkts[d].Add(1)
				}
			}
		}()
		var free time.Time
		rng := rand.New(rand.NewPCG(uint64(d)+1, 2026))
		buf := make([]byte, 65536)
		for {
			n, err := from.Read(buf)
			if err != nil {
				log.Fatalf("read tun: %v", err)
			}
			if *noUDP && n >= 20 && buf[0]>>4 == 4 && buf[9] == unix.IPPROTO_UDP {
				continue
			}
			now := time.Now()
			if down(now) || rng.Float64() < *loss {
				st.drops[d].Add(1)
				continue
			}
			out := now
			if *rate > 0 {
				start := now
				if free.After(now) {
					start = free
				}
				if start.Sub(now) > *queue {
					st.drops[d].Add(1)
					continue
				}
				out = start.Add(time.Duration(float64(n*8) / *rate * float64(time.Second)))
				free = out
			}
			at := out.Add(*delay)
			if *jitter > 0 {
				at = at.Add(time.Duration(rng.Int64N(int64(2**jitter+1))) - *jitter)
			}
			line <- pkt{append([]byte(nil), buf[:n]...), at}
		}
	}
	go dir(0, a, b)
	go dir(1, b, a)
	write := func() {
		s := Stats{
			UpBytes: st.bytes[0].Load(), DownBytes: st.bytes[1].Load(),
			UpPackets: st.pkts[0].Load(), DownPackets: st.pkts[1].Load(),
			UpDrops: st.drops[0].Load(), DownDrops: st.drops[1].Load(),
		}
		j, _ := json.Marshal(s)
		_ = os.WriteFile(*statsPath+".tmp", j, 0o644)
		_ = os.Rename(*statsPath+".tmp", *statsPath)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, os.Interrupt, syscall.SIGUSR1)
	tick := time.NewTicker(50 * time.Millisecond)
	for {
		select {
		case <-tick.C:
			write()
		case s := <-sig:
			if s == syscall.SIGUSR1 {
				downUntil.Store(time.Now().Add(*outage).UnixNano())
				continue
			}
			write()
			return
		}
	}
}

func readStats(path string) Stats {
	start := time.Now()
	for {
		fi, err := os.Stat(path)
		if err == nil && fi.ModTime().After(start) {
			break
		}
		if time.Since(start) > 5*time.Second {
			log.Fatalf("the link wrote no counters for 5 seconds")
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatalf("read the link counters: %v", err)
	}
	var s Stats
	if err := json.Unmarshal(b, &s); err != nil {
		log.Fatalf("read the link counters: %v", err)
	}
	return s
}

func floodMain(args []string) {
	fs := flag.NewFlagSet("flood", flag.ExitOnError)
	rate := fs.Int("rate", 500_000, "bytes of output per second")
	dur := fs.Duration("dur", 8*time.Second, "length of the flood")
	_ = fs.Parse(args)
	old, err := term.MakeRaw(0)
	if err != nil {
		log.Fatal(err)
	}
	ws, err := unix.IoctlGetWinsize(1, unix.TIOCGWINSZ)
	if err != nil {
		log.Fatal(err)
	}
	rows := int(ws.Row)
	var mu sync.Mutex
	var keys int
	var last byte = '-'
	state := "FLOOD-RUN"
	w := func(s string) { _, _ = os.Stdout.WriteString(s) }
	status := func() string {
		return fmt.Sprintf("\x1b7\x1b[%d;1H\x1b[2KKEYS[%d:%c] %s\x1b8", rows, keys, last, state)
	}
	mu.Lock()
	w(fmt.Sprintf("\x1b[2J\x1b[1;%dr\x1b[%d;1H", rows-1, rows-1) + status())
	mu.Unlock()
	quit := make(chan struct{})
	go func() {
		buf := make([]byte, 64)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				close(quit)
				return
			}
			mu.Lock()
			for _, c := range buf[:n] {
				if c == 'Q' {
					mu.Unlock()
					close(quit)
					return
				}
				keys++
				last = c
			}
			w(status())
			mu.Unlock()
		}
	}()
	const tick = 10 * time.Millisecond
	per := *rate / int(time.Second/tick)
	var lineNo int
	var line []byte
	end := time.Now().Add(*dur)
	t := time.NewTicker(tick)
	for now := range t.C {
		if now.After(end) {
			break
		}
		var chunk bytes.Buffer
		for chunk.Len() < per {
			line = fmt.Appendf(line[:0], "L%07d ", lineNo)
			for len(line) < 78 {
				line = append(line, byte('a'+(lineNo+len(line))%26))
			}
			line = append(line, '\r', '\n')
			chunk.Write(line)
			lineNo++
		}
		mu.Lock()
		w(chunk.String())
		mu.Unlock()
	}
	t.Stop()
	mu.Lock()
	state = fmt.Sprintf("FLOOD-DONE %d", lineNo)
	w(status())
	mu.Unlock()
	<-quit
	w("\x1b[r\x1b[2J\x1b[H")
	_ = term.Restore(0, old)
}

type Result struct {
	Name         string    `json:"name"`
	Command      []string  `json:"command"`
	ConnectMs    []float64 `json:"connect_ms"`
	Keys         []float64 `json:"key_to_screen_ms"`
	Lost         int       `json:"keys_lost"`
	Typing       Stats     `json:"typing_link"`
	FloodKeys    []float64 `json:"flood_key_to_screen_ms"`
	FloodLost    int       `json:"flood_keys_lost"`
	FloodSeconds float64   `json:"flood_seconds"`
	FloodWrite   float64   `json:"flood_write_seconds"`
	FloodBytes   int       `json:"flood_bytes"`
	Flood        Stats     `json:"flood_link"`
	RecoveryMs   []float64 `json:"recovery_ms"`
	Idle         *Idle     `json:"idle,omitempty"`
	NearCPUms    float64   `json:"near_cpu_ms"`
	FarCPUms     float64   `json:"far_cpu_ms"`
	Final        string    `json:"final_screen"`
}

const clkTck = 100

type proc struct {
	ppid  int
	ticks int64
}

func procs() map[int]proc {
	out := map[int]proc{}
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		i := bytes.LastIndexByte(b, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(string(b[i+2:]))
		if len(f) < 15 {
			continue
		}
		ppid, _ := strconv.Atoi(f[1])
		var t int64
		for _, k := range f[11:15] {
			v, _ := strconv.ParseInt(k, 10, 64)
			t += v
		}
		out[pid] = proc{ppid, t}
	}
	return out
}

type Idle struct {
	Attaches     int     `json:"attaches"`
	Seconds      float64 `json:"seconds"`
	NearSwitches int64   `json:"near_switches"`
	FarSwitches  int64   `json:"far_switches"`
	NearCPUms    float64 `json:"near_cpu_ms"`
	FarCPUms     float64 `json:"far_cpu_ms"`
}

func switches(pid int) int64 {
	tasks, _ := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
	var n int64
	for _, t := range tasks {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%s/status", pid, t.Name()))
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(b), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if ok && (k == "voluntary_ctxt_switches" || k == "nonvoluntary_ctxt_switches") {
				c, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
				n += c
			}
		}
	}
	return n
}

func idleCost(roots []int, far string, skip int) (nearSw, farSw, nearT, farT int64) {
	ps := procs()
	in := map[int]bool{}
	for _, r := range roots {
		maps.Copy(in, tree(ps, r))
	}
	for pid, p := range ps {
		switch {
		case pid == skip:
		case in[pid]:
			nearSw += switches(pid)
			nearT += p.ticks
		default:
			if l, err := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", pid)); err == nil && l == far {
				farSw += switches(pid)
				farT += p.ticks
			}
		}
	}
	return
}

func tree(ps map[int]proc, root int) map[int]bool {
	in := map[int]bool{root: true}
	for changed := true; changed; {
		changed = false
		for pid, p := range ps {
			if !in[pid] && in[p.ppid] {
				in[pid] = true
				changed = true
			}
		}
	}
	return in
}

func cpu(root int, far string) (near, farT int64) {
	ps := procs()
	in := tree(ps, root)
	for pid, p := range ps {
		if in[pid] {
			near += p.ticks
			continue
		}
		if l, err := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", pid)); err == nil && l == far {
			farT += p.ticks
		}
	}
	return near, farT
}

func pct(v []float64, p int) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	return s[min(len(s)-1, len(s)*p/100)]
}

func runMain(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	name := fs.String("name", "", "name of the client")
	statsPath := fs.String("stats", "", "counters of the link")
	outPath := fs.String("out", "", "result file")
	nsPath := fs.String("ns", "", "network namespace of the far side")
	linkPid := fs.Int("link", 0, "pid of wanbench link, for the outage")
	outage := fs.Duration("outage", 10*time.Second, "length of the outage of the link")
	outages := fs.Int("outages", 3, "outages in the outage phase")
	ready := fs.String("ready", "WANBENCH-READY", "text in the pane that shows the first screen")
	cleanup := fs.String("cleanup", "", "shell command to run after each client exits")
	connects := fs.Int("connects", 3, "extra connects for the time to the first screen")
	phases := fs.String("phases", "type,flood", "phases to run: idle, type, flood, outage")
	idleDur := fs.Duration("idle", 30*time.Second, "length of the idle phase")
	attaches := fs.Int("attaches", 1, "clients attached at once in the idle phase")
	keysPerLine := fs.Int("keys", 50, "keys per line")
	lines := fs.Int("lines", 2, "lines of keys")
	floodRate := fs.Int("flood-rate", 500_000, "bytes per second of the flood")
	floodDur := fs.Duration("flood-dur", 8*time.Second, "length of the flood")
	floodBin := fs.String("flood-bin", "", "path of wanbench for the far pane")
	_ = fs.Parse(args)
	argv := fs.Args()
	if len(argv) == 0 {
		log.Fatal("run: no command")
	}
	farNS, err := os.Readlink(*nsPath)
	if err != nil {
		log.Fatal(err)
	}
	step := func(s string, a ...any) { log.Printf("%s: %s", *name, fmt.Sprintf(s, a...)) }
	clean := func() {
		if *cleanup != "" {
			_ = exec.Command("sh", "-c", *cleanup).Run()
		}
	}
	start := func() (*tuitest.Terminal, float64) {
		t0 := time.Now()
		t, err := tuitest.Start(argv, tuitest.WithSize(100, 30), tuitest.WithTerm("xterm-256color"), tuitest.WithInheritEnv())
		if err != nil {
			log.Fatal(err)
		}
		if err := t.WaitForText(*ready, 60*time.Second); err != nil {
			log.Fatalf("%s never showed the pane: %v\n%s", *name, err, t.Snapshot())
		}
		return t, float64(time.Since(t0).Microseconds()) / 1000
	}
	res := Result{Name: *name, Command: argv}
	for i := range *connects {
		t, ms := start()
		step("connect %d: %.1f ms", i, ms)
		res.ConnectMs = append(res.ConnectMs, ms)
		clean()
		_ = t.Close()
		time.Sleep(time.Second)
	}
	t, ms := start()
	res.ConnectMs = append(res.ConnectMs, ms)
	defer func() { clean(); _ = t.Close() }()
	watchdog := time.AfterFunc(8*time.Minute, func() {
		log.Fatalf("%s: no result after 8 minutes\n%s", *name, t.Snapshot())
	})
	defer watchdog.Stop()
	n0, f0 := cpu(t.Pid(), farNS)
	time.Sleep(time.Second)
	send := func(s string) {
		if err := t.Type(s); err != nil {
			log.Fatalf("type: %v", err)
		}
	}
	waitText := func(s string, d time.Duration) (time.Duration, bool) {
		t0 := time.Now()
		for time.Since(t0) < d {
			if strings.Contains(t.Screen().Text(), s) {
				return time.Since(t0), true
			}
			time.Sleep(500 * time.Microsecond)
		}
		return d, false
	}
	has := func(p string) bool { return strings.Contains(","+*phases+",", ","+p+",") }
	rng := rand.New(rand.NewPCG(7, 7))
	if has("idle") {
		step("idle")
		roots := []int{t.Pid()}
		for range *attaches - 1 {
			x, _ := start()
			defer func() { _ = x.Close() }()
			roots = append(roots, x.Pid())
		}
		send("clear\r")
		time.Sleep(3 * time.Second)
		ns0, fs0, nt0, ft0 := idleCost(roots, farNS, *linkPid)
		t0 := time.Now()
		time.Sleep(*idleDur)
		ns1, fs1, nt1, ft1 := idleCost(roots, farNS, *linkPid)
		res.Idle = &Idle{
			Attaches:     len(roots),
			Seconds:      time.Since(t0).Seconds(),
			NearSwitches: ns1 - ns0,
			FarSwitches:  fs1 - fs0,
			NearCPUms:    float64(nt1-nt0) * 1000 / clkTck,
			FarCPUms:     float64(ft1-ft0) * 1000 / clkTck,
		}
		step("idle: %d near and %d far switches in %.0f s", res.Idle.NearSwitches, res.Idle.FarSwitches, res.Idle.Seconds)
	}
	if has("type") {
		step("type")
		send("clear\r")
		time.Sleep(2 * time.Second)
		before := readStats(*statsPath)
		for l := range *lines {
			mark := fmt.Sprintf("W%dB:", l)
			send("echo " + mark)
			if _, ok := waitText(mark, 30*time.Second); !ok {
				log.Fatalf("%s: the prompt never showed %s\n%s", *name, mark, t.Snapshot())
			}
			time.Sleep(1500 * time.Millisecond)
			col, row, _ := tuitest.Find(t.Screen(), mark)
			col += len(mark)
			for i := range *keysPerLine {
				ch := string(rune('a' + rng.IntN(26)))
				sent := time.Now()
				send(ch)
				for {
					if c := t.Screen().Cell(col+i, row); c.Content == ch {
						res.Keys = append(res.Keys, float64(time.Since(sent).Microseconds())/1000)
						break
					}
					if time.Since(sent) > 5*time.Second {
						res.Lost++
						break
					}
					time.Sleep(500 * time.Microsecond)
				}
				if res.Lost >= 3 && len(res.Keys) == 0 {
					log.Fatalf("%s: no key came back to the screen\n%s", *name, t.Snapshot())
				}
				time.Sleep(120*time.Millisecond + time.Duration(rng.IntN(60))*time.Millisecond)
			}
			send("\x15\r")
			time.Sleep(1500 * time.Millisecond)
		}
		res.Typing = readStats(*statsPath).minus(before)
	}
	if has("flood") {
		step("flood")
		send("clear\r")
		time.Sleep(2 * time.Second)
		before := readStats(*statsPath)
		send(fmt.Sprintf("%s flood -rate %d -dur %s\r", *floodBin, *floodRate, *floodDur))
		if _, ok := waitText("KEYS[0:-] FLOOD-RUN", 60*time.Second); !ok {
			log.Fatalf("%s: the flood never started\n%s", *name, t.Snapshot())
		}
		t0 := time.Now()
		res.FloodWrite = floodDur.Seconds()
		res.FloodBytes = *floodRate * int(floodDur.Seconds())
		for i := 1; time.Since(t0) < *floodDur; i++ {
			ch := string(rune('a' + rng.IntN(26)))
			sent := time.Now()
			send(ch)
			if d, ok := waitText(fmt.Sprintf("KEYS[%d:%s]", i, ch), 10*time.Second); ok {
				res.FloodKeys = append(res.FloodKeys, float64(time.Since(sent).Microseconds())/1000)
				_ = d
			} else {
				res.FloodLost++
			}
			time.Sleep(150*time.Millisecond + time.Duration(rng.IntN(100))*time.Millisecond)
		}
		if _, ok := waitText("FLOOD-DONE", 4*time.Minute); !ok {
			step("the flood never ended on the screen")
		}
		res.FloodSeconds = time.Since(t0).Seconds()
		res.Flood = readStats(*statsPath).minus(before)
		send("Q")
		time.Sleep(2 * time.Second)
	}
	if has("outage") {
		for i := range *outages {
			step("outage %d", i)
			send("clear\r")
			time.Sleep(3 * time.Second)
			if err := syscall.Kill(*linkPid, syscall.SIGUSR1); err != nil {
				log.Fatalf("start the outage: %v", err)
			}
			end := time.Now().Add(*outage)
			time.Sleep(2 * time.Second)
			want := fmt.Sprintf("R%dZ", 42+i)
			send(fmt.Sprintf("echo R$((%d+42))Z\r", i))
			time.Sleep(time.Until(end))
			got := -1.0
			for time.Since(end) < 2*time.Minute {
				if strings.Contains(t.Screen().Text(), want) {
					got = float64(time.Since(end).Microseconds()) / 1000
					break
				}
				if _, done := t.ExitStatus(); done {
					step("the client exited")
					break
				}
				time.Sleep(500 * time.Microsecond)
			}
			step("recovery %.0f ms", got)
			res.RecoveryMs = append(res.RecoveryMs, got)
			if got < 0 {
				break
			}
		}
	}
	n1, f1 := cpu(t.Pid(), farNS)
	res.NearCPUms = float64(n1-n0) * 1000 / clkTck
	res.FarCPUms = float64(f1-f0) * 1000 / clkTck
	res.Final = t.Screen().Text()
	b, _ := json.MarshalIndent(res, "", "  ")
	if err := os.WriteFile(*outPath, append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println(res.line())
}

func (r Result) recovery() string {
	if len(r.RecoveryMs) == 0 {
		return "-"
	}
	var parts []string
	for _, v := range r.RecoveryMs {
		if v < 0 {
			parts = append(parts, "never")
			continue
		}
		parts = append(parts, fmt.Sprintf("%.1f", v/1000))
	}
	return strings.Join(parts, ", ") + " s"
}

func (r Result) line() string {
	rec := r.recovery()
	return fmt.Sprintf("%-12s connect %6.0f ms  keys p50 %6.1f p95 %6.1f lost %d  flood keys p50 %6.1f p95 %6.1f lost %d  flood %5.1f s %8d B down  recovery %s  cpu near %5.0f far %5.0f ms",
		r.Name, pct(r.ConnectMs, 50), pct(r.Keys, 50), pct(r.Keys, 95), r.Lost,
		pct(r.FloodKeys, 50), pct(r.FloodKeys, 95), r.FloodLost, r.FloodSeconds, r.Flood.DownBytes, rec, r.NearCPUms, r.FarCPUms)
}

func reportMain(dirs []string) {
	fmt.Println("| Link | Client | Connect p50 | Key p50 | Key p95 | Key p50, flood | Key p95, flood | Flood to screen | MB down, flood | Recovery | CPU near | CPU far | CPU total |")
	fmt.Println("|---|---|---|---|---|---|---|---|---|---|---|---|---|")
	ms := func(v []float64, p int) string {
		if len(v) == 0 {
			return "-"
		}
		return fmt.Sprintf("%.1f ms", pct(v, p))
	}
	var idle []string
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "*.json"))
		slices.Sort(files)
		link := filepath.Base(d)
		for _, f := range files {
			if filepath.Base(f) == "link.json" {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				log.Fatal(err)
			}
			var r Result
			if err := json.Unmarshal(b, &r); err != nil || r.Name == "" {
				continue
			}
			flood, mb := "-", "-"
			if r.FloodWrite > 0 {
				flood = fmt.Sprintf("%.1f s", r.FloodSeconds)
				mb = fmt.Sprintf("%.2f", float64(r.Flood.DownBytes)/1e6)
			}
			rec := r.recovery()
			lo, hi := slices.Min(r.ConnectMs), slices.Max(r.ConnectMs)
			fmt.Printf("| %s | %s | %.0f ms (%.0f to %.0f) | %s | %s | %s | %s | %s | %s | %s | %.2f s | %.2f s | %.2f s |\n",
				link, r.Name, pct(r.ConnectMs, 50), lo, hi, ms(r.Keys, 50), ms(r.Keys, 95),
				ms(r.FloodKeys, 50), ms(r.FloodKeys, 95), flood, mb, rec, r.NearCPUms/1000, r.FarCPUms/1000, (r.NearCPUms+r.FarCPUms)/1000)
			if r.Idle != nil {
				idle = append(idle, fmt.Sprintf("| %s | %s | %d | %.0f s | %.1f | %.1f | %.0f ms | %.0f ms |",
					link, r.Name, max(r.Idle.Attaches, 1), r.Idle.Seconds, float64(r.Idle.NearSwitches)/r.Idle.Seconds, float64(r.Idle.FarSwitches)/r.Idle.Seconds, r.Idle.NearCPUms, r.Idle.FarCPUms))
			}
		}
	}
	if len(idle) > 0 {
		fmt.Println()
		fmt.Println("| Link | Client | Attaches | Idle | Switches/s near | Switches/s far | CPU near | CPU far |")
		fmt.Println("|---|---|---|---|---|---|---|---|")
		for _, l := range idle {
			fmt.Println(l)
		}
	}
}

func timeMain(args []string) {
	fs := flag.NewFlagSet("time", flag.ExitOnError)
	out := fs.String("o", "", "file for the times")
	_ = fs.Parse(args)
	argv := fs.Args()
	if len(argv) == 0 {
		log.Fatal("time needs a command")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if cmd.ProcessState == nil {
		log.Fatal(err)
	}
	if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
		line := fmt.Sprintf("%.2f %.2f %d\n", time.Duration(ru.Utime.Nano()).Seconds(), time.Duration(ru.Stime.Nano()).Seconds(), ru.Maxrss)
		_ = os.WriteFile(*out, []byte(line), 0o644)
	}
	if ee, ok := err.(*exec.ExitError); ok {
		os.Exit(ee.ExitCode())
	}
	if err != nil {
		log.Fatal(err)
	}
}
