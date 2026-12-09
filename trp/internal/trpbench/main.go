// Command trpbench measures keystroke echo latency while a bulk transfer
// shares the connection, over an in-process emulated link. It is the
// head-of-line test of the protocol study, run on the real TRP transport and
// stream families, with and without the bulk lane pacer.
//
//	go run ./internal/trpbench -dur 10s -loss 0,0.01,0.05
package main

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/internal/linkshim"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"
)

type result struct {
	sent, echoed int
	lat          []time.Duration
	bulkBytes    int64
	dur          time.Duration
	upDrops      int64
	downDrops    int64
	pacer        session.PacerStats
}

func pct(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := slices.Clone(d)
	slices.Sort(s)
	return s[int(float64(len(s)-1)*p)]
}

func ms(d time.Duration) string { return strconv.FormatFloat(float64(d)/1e6, 'f', 2, 64) }

func run(carrier, variant string, prof linkshim.Profile, dur time.Duration) (result, error) {
	var res result
	id, err := transport.GenerateIdentity()
	if err != nil {
		return res, err
	}
	l, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{})
	if err != nil {
		return res, err
	}
	defer func() { _ = l.Shutdown() }()
	shim, err := linkshim.New(l.Addr().String(), prof, prof, 42)
	if err != nil {
		return res, err
	}
	defer shim.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var pacer atomic.Pointer[session.Pacer]
	go func() {
		c, err := l.Accept(ctx)
		if err != nil {
			return
		}
		transport.Admit(c)
		go func() {
			for {
				open, st, err := session.AcceptStream(ctx, c)
				if err != nil {
					return
				}
				if frame.Family(open.Family) == frame.FamilyInput {
					go func() { _, _ = io.Copy(st, st) }()
				}
			}
		}()
		if variant == "idle" {
			return
		}
		var p *session.Pacer
		if variant == "paced" {
			p = session.NewPacer(c.RTTStats)
			pacer.Store(p)
		}
		st, err := session.OpenStream(ctx, c, session.StreamOpen{Family: uint32(frame.FamilyTransfer), Transfer: 1}, p)
		if err != nil {
			return
		}
		chunk := make([]byte, 16<<10)
		for ctx.Err() == nil {
			if _, err := st.Write(chunk); err != nil {
				return
			}
		}
	}()

	d := &transport.Dialer{Pin: id.Pin(), NoQUIC: carrier != "quic", NoTCP: carrier != "tcp"}
	dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
	c, err := d.Dial(dctx, shim.Addr())
	dcancel()
	if err != nil {
		return res, err
	}
	defer func() { _ = c.CloseWithError(0, "") }()
	var bulk atomic.Int64
	go func() {
		_, st, err := session.AcceptStream(ctx, c)
		if err != nil {
			return
		}
		buf := make([]byte, 64<<10)
		for {
			n, err := st.Read(buf)
			bulk.Add(int64(n))
			if err != nil {
				return
			}
		}
	}()
	in, err := session.OpenStream(ctx, c, session.StreamOpen{Family: uint32(frame.FamilyInput), Pane: "bench"}, nil)
	if err != nil {
		return res, err
	}
	time.Sleep(2 * time.Second)
	bulk.Store(0)
	up0, down0 := shim.Stats.UpDrops.Load(), shim.Stats.DownDrops.Load()

	var mu sync.Mutex
	sentAt := map[uint64]time.Time{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 16)
		for {
			if _, err := io.ReadFull(in, buf); err != nil {
				return
			}
			seq := binary.BigEndian.Uint64(buf)
			mu.Lock()
			if at, ok := sentAt[seq]; ok {
				res.lat = append(res.lat, time.Since(at))
				res.echoed++
			}
			mu.Unlock()
		}
	}()
	start := time.Now()
	tick := time.NewTicker(20 * time.Millisecond)
	key := make([]byte, 16)
	for seq := uint64(1); time.Since(start) < dur; seq++ {
		<-tick.C
		binary.BigEndian.PutUint64(key, seq)
		mu.Lock()
		sentAt[seq] = time.Now()
		res.sent++
		mu.Unlock()
		if _, err := in.Write(key); err != nil {
			return res, err
		}
	}
	tick.Stop()
	res.dur = time.Since(start)
	res.bulkBytes = bulk.Load()
	time.Sleep(time.Second)
	res.upDrops, res.downDrops = shim.Stats.UpDrops.Load()-up0, shim.Stats.DownDrops.Load()-down0
	if p := pacer.Load(); p != nil {
		res.pacer = p.Stats()
	}
	mu.Lock()
	defer mu.Unlock()
	res.lat = slices.Clone(res.lat)
	return res, nil
}

func main() {
	dur := flag.Duration("dur", 10*time.Second, "typing time per run")
	delay := flag.Duration("delay", 25*time.Millisecond, "one-way delay")
	rate := flag.Float64("rate", 20e6, "bottleneck in bits per second, each way")
	losses := flag.String("loss", "0,0.01,0.05", "loss rates to run")
	variants := flag.String("variants", "idle,unpaced,paced", "idle, unpaced, paced")
	carriers := flag.String("carriers", "quic", "quic, tcp (the TCP relay adds delay only)")
	flag.Parse()
	fmt.Printf("Link: %v one-way delay, %.0f Mbit/s each way, 50 ms drop-tail queue. Keys every 20 ms for %v.\n\n", *delay, *rate/1e6, *dur)
	fmt.Println("| loss | carrier | variant | keys echoed | p50 ms | p95 ms | p99 ms | max ms | bulk MB/s | link drops up/down | pacer rate MB/s | pacer cuts |")
	fmt.Println("|---|---|---|---|---|---|---|---|---|---|---|---|")
	for _, ls := range strings.Split(*losses, ",") {
		loss, err := strconv.ParseFloat(ls, 64)
		if err != nil {
			log.Fatal(err)
		}
		for _, carrier := range strings.Split(*carriers, ",") {
			for _, v := range strings.Split(*variants, ",") {
				prof := linkshim.Profile{Delay: *delay, Loss: loss, Rate: *rate, Queue: 50 * time.Millisecond}
				r, err := run(carrier, v, prof, *dur)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %s loss %v: %v\n", carrier, v, loss, err)
					continue
				}
				pr, cuts := "", ""
				if v == "paced" {
					pr = strconv.FormatFloat(r.pacer.Rate/1e6, 'f', 2, 64)
					cuts = strconv.Itoa(r.pacer.Cuts)
				}
				fmt.Printf("| %g%% | %s | %s | %d/%d | %s | %s | %s | %s | %.2f | %d/%d | %s | %s |\n",
					loss*100, carrier, v, r.echoed, r.sent, ms(pct(r.lat, 0.5)), ms(pct(r.lat, 0.95)), ms(pct(r.lat, 0.99)), ms(pct(r.lat, 1)),
					float64(r.bulkBytes)/r.dur.Seconds()/1e6, r.upDrops, r.downDrops, pr, cuts)
			}
		}
	}
}
