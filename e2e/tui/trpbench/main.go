//go:build linux

// Command trpbench measures typing and a flood over an impaired link, for
// tuios over SSH, over TRP, and over TRP with screen state and predictive
// echo. run.sh in this folder sets up the link and runs every client.
//
//	trpbench link -ns PATH -delay 50ms -loss 0.01 -rate 2e6 -stats FILE
//	    joins this network namespace to the one at PATH with two tun
//	    devices, 10.9.0.1 here and 10.9.0.2 there, and moves the packets
//	    between them with a one-way delay, random loss and a rate limit with
//	    a 100 ms drop-tail queue, in each direction. The kernel TCP and UDP of
//	    both sides see real loss. It writes its counters to FILE.
//
//	trpbench run -name NAME -stats FILE -out FILE [-capture CMD] -- ARGV...
//	    starts ARGV in a 100x30 terminal, types 4 lines of 50 keys and times
//	    each key from the write to the cell that shows it, then runs a paced
//	    flood of 2.8 MB and times it to its last line. It counts the bytes of
//	    each phase at the link, and compares the final screen with the output
//	    of CMD, the screen of the far pane.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"golang.org/x/sys/unix"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		log.Fatal("usage: trpbench link|run ...")
	}
	switch os.Args[1] {
	case "link":
		linkMain(os.Args[2:])
	case "run":
		runMain(os.Args[2:])
	default:
		log.Fatalf("unknown command %q", os.Args[1])
	}
}

type Stats struct {
	UpBytes, DownBytes     int64
	UpPackets, DownPackets int64
	UpDrops, DownDrops     int64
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
	delay := fs.Duration("delay", 50*time.Millisecond, "one-way delay")
	loss := fs.Float64("loss", 0, "chance of a packet loss, each direction")
	rate := fs.Float64("rate", 0, "rate limit in bits per second, each direction; 0 for none")
	queue := fs.Duration("queue", 100*time.Millisecond, "drop-tail queue at the rate limit")
	statsPath := fs.String("stats", "", "file for the counters")
	_ = fs.Parse(args)

	runtime.LockOSThread()
	a, err := openTun("trpa")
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
	b, err := openTun("trpb")
	if err != nil {
		log.Fatal(err)
	}
	if err := unix.Setns(int(self.Fd()), unix.CLONE_NEWNET); err != nil {
		log.Fatalf("setns back: %v", err)
	}
	runtime.UnlockOSThread()
	for _, c := range [][]string{
		{"ip", "addr", "add", "10.9.0.1/24", "dev", "trpa"},
		{"ip", "link", "set", "trpa", "up"},
		{"nsenter", "--net=" + *ns, "ip", "link", "set", "lo", "up"},
		{"nsenter", "--net=" + *ns, "ip", "addr", "add", "10.9.0.2/24", "dev", "trpb"},
		{"nsenter", "--net=" + *ns, "ip", "link", "set", "trpb", "up"},
	} {
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			log.Fatalf("%v: %v: %s", c, err, out)
		}
	}
	var st struct {
		bytes, pkts, drops [2]atomic.Int64
	}
	dir := func(d int, from, to *os.File) {
		type pkt struct {
			b  []byte
			at time.Time
		}
		line := make(chan pkt, 1<<16)
		go func() {
			for p := range line {
				if w := time.Until(p.at); w > 0 {
					time.Sleep(w)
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
			if rng.Float64() < *loss {
				st.drops[d].Add(1)
				continue
			}
			now := time.Now()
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
			line <- pkt{append([]byte(nil), buf[:n]...), out.Add(*delay)}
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
	signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
	tick := time.NewTicker(50 * time.Millisecond)
	for {
		select {
		case <-tick.C:
			write()
		case <-sig:
			write()
			return
		}
	}
}

func readStats(path string) Stats {
	time.Sleep(120 * time.Millisecond)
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

func (s Stats) minus(o Stats) Stats {
	return Stats{s.UpBytes - o.UpBytes, s.DownBytes - o.DownBytes, s.UpPackets - o.UpPackets, s.DownPackets - o.DownPackets, s.UpDrops - o.UpDrops, s.DownDrops - o.DownDrops}
}

type Result struct {
	Name         string    `json:"name"`
	Command      []string  `json:"command"`
	Keys         []float64 `json:"key_to_screen_ms"`
	P50, P95     float64   `json:"-"`
	Lost         int       `json:"keys_lost"`
	Typing       Stats     `json:"typing_link"`
	FloodSeconds float64   `json:"flood_seconds"`
	Flood        Stats     `json:"flood_link"`
	FarLines     int       `json:"far_lines"`
	Missing      []string  `json:"missing_lines"`
	Final        string    `json:"final_screen"`
}

func runMain(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	name := fs.String("name", "", "name of the client")
	statsPath := fs.String("stats", "", "counters of the link")
	outPath := fs.String("out", "", "result file")
	ready := fs.String("ready", "╰──", "text that shows the client is up")
	capture := fs.String("capture", "", "shell command that prints the screen of the far pane")
	keysPerLine := fs.Int("keys", 50, "keys per line")
	lines := fs.Int("lines", 4, "lines of keys")
	_ = fs.Parse(args)
	argv := fs.Args()
	if len(argv) == 0 {
		log.Fatal("run: no command")
	}
	term, err := tuitest.Start(argv, tuitest.WithSize(100, 30), tuitest.WithTerm("xterm-256color"), tuitest.WithInheritEnv())
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = term.Close() }()
	watchdog := time.AfterFunc(4*time.Minute, func() {
		log.Fatalf("%s: no result after 4 minutes\n%s", *name, term.Snapshot())
	})
	defer watchdog.Stop()
	step := func(s string) { log.Printf("%s: %s", *name, s) }
	step("start")
	if err := term.WaitForText(*ready, 60*time.Second); err != nil {
		log.Fatalf("%s never came up: %v\n%s", *name, err, term.Snapshot())
	}
	time.Sleep(2 * time.Second)
	send := func(s string) {
		if err := term.Type(s); err != nil {
			log.Fatalf("type: %v", err)
		}
	}
	send("clear\r")
	time.Sleep(2 * time.Second)

	res := Result{Name: *name, Command: argv}
	rng := rand.New(rand.NewPCG(7, 7))
	before := readStats(*statsPath)
	for range *lines {
		send("echo ")
		time.Sleep(1500 * time.Millisecond)
		col, row, _ := term.Screen().Cursor()
		for i := range *keysPerLine {
			ch := string(rune('a' + rng.IntN(26)))
			sent := time.Now()
			send(ch)
			for {
				if c := term.Screen().Cell(col+i, row); c.Content == ch {
					res.Keys = append(res.Keys, float64(time.Since(sent).Microseconds())/1000)
					break
				}
				if time.Since(sent) > 5*time.Second {
					res.Lost++
					break
				}
				time.Sleep(500 * time.Microsecond)
			}
			time.Sleep(120*time.Millisecond + time.Duration(rng.IntN(60))*time.Millisecond)
		}
		send("\r")
		time.Sleep(1500 * time.Millisecond)
	}
	res.Typing = readStats(*statsPath).minus(before)
	sorted := slices.Clone(res.Keys)
	slices.Sort(sorted)
	if len(sorted) > 0 {
		res.P50 = sorted[len(sorted)/2]
		res.P95 = sorted[len(sorted)*95/100]
	}

	step("flood")
	send("clear\r")
	time.Sleep(2 * time.Second)
	before = readStats(*statsPath)
	start := time.Now()
	send("for i in $(seq 100 499); do seq $((i*1000)) $((i*1000+999)); sleep 0.01; done; echo FLOOD-$((40+2))\r")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Count(s.Text(), "FLOOD-42") > 0 && strings.Contains(s.Text(), "499999")
	}, 2*time.Minute); err != nil {
		log.Printf("%s: the flood never ended on the screen: %v", *name, err)
	}
	res.FloodSeconds = time.Since(start).Seconds()
	_ = term.WaitStable(10 * time.Second)
	res.Flood = readStats(*statsPath).minus(before)
	res.Final = term.Screen().Text()
	if *capture != "" {
		out, err := exec.Command("sh", "-c", *capture).CombinedOutput()
		if err != nil {
			log.Printf("%s: capture: %v: %s", *name, err, out)
		}
		far := string(out)
		for l := range strings.SplitSeq(far, "\n") {
			if strings.TrimSpace(l) != "" {
				res.FarLines++
			}
		}
		res.Missing = missingLines(far, res.Final)
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	if err := os.WriteFile(*outPath, append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%-12s keys p50 %7.1f ms  p95 %7.1f ms  lost %d  typing down %7d B  flood %6.1f s  flood down %8d B  missing %d of %d\n",
		res.Name, res.P50, res.P95, res.Lost, res.Typing.DownBytes, res.FloodSeconds, res.Flood.DownBytes, len(res.Missing), res.FarLines)
}

func missingLines(far, near string) []string {
	rows := strings.Split(near, "\n")
	var missing []string
	at := 0
	for line := range strings.SplitSeq(far, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		i := slices.IndexFunc(rows[at:], func(r string) bool { return strings.Contains(r, line) })
		if i < 0 {
			missing = append(missing, line)
			continue
		}
		at += i + 1
	}
	return missing
}
