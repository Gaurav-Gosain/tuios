package session

import (
	"context"
	"encoding/binary"
	"io"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/internal/linkshim"
	"tuios.dev/trp/transport"
)

func pair(t *testing.T, quic bool, prof linkshim.Profile) (client, server transport.Conn) {
	t.Helper()
	client, server, _ = pairShim(t, quic, prof)
	return client, server
}

func pairShim(t *testing.T, quic bool, prof linkshim.Profile) (client, server transport.Conn, shim *linkshim.Shim) {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Shutdown() })
	sh, err := linkshim.New(l.Addr().String(), prof, prof, 3)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sh.Close() })
	ctx := ctx10(t)
	got := make(chan transport.Conn, 1)
	go func() {
		c, err := l.Accept(ctx)
		if err == nil {
			transport.Admit(c)
			got <- c
		}
	}()
	c, err := (&transport.Dialer{Pin: id.Pin(), NoQUIC: !quic, NoTCP: quic}).Dial(ctx, sh.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseWithError(0, "") })
	select {
	case s := <-got:
		t.Cleanup(func() { _ = s.CloseWithError(0, "") })
		return c, s, sh
	case <-ctx.Done():
		t.Fatal("no server connection")
		return nil, nil, nil
	}
}

func TestE2EStreamFamiliesAreRouted(t *testing.T) {
	for _, quic := range []bool{true, false} {
		t.Run(map[bool]string{true: "quic", false: "tcp"}[quic], func(t *testing.T) {
			c, s := pair(t, quic, linkshim.Profile{Delay: 5 * time.Millisecond})
			ctx := ctx10(t)
			bad, err := c.OpenStream(ctx)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := frame.Append(nil, frame.TypeStreamOpen, (&StreamOpen{Family: 99}).Append(nil))
			if _, err := bad.Write(raw); err != nil {
				t.Fatal(err)
			}
			opens := []StreamOpen{
				{Family: uint32(frame.FamilyControl)},
				{Family: uint32(frame.FamilyPaneOutput), Pane: "p1"},
				{Family: uint32(frame.FamilyInput), Pane: "p1"},
				{Family: uint32(frame.FamilyTransfer), Transfer: 42},
			}
			for _, o := range opens {
				st, err := OpenStream(ctx, c, o, NewPacer(c.RTTStats))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := st.Write([]byte("x")); err != nil {
					t.Fatal(err)
				}
			}
			for _, want := range opens {
				got, st, err := AcceptStream(ctx, s)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("got %+v, want %+v", got, want)
				}
				b := make([]byte, 1)
				if _, err := io.ReadFull(st, b); err != nil || b[0] != 'x' {
					t.Fatalf("first byte after StreamOpen: %q %v", b, err)
				}
			}
			_ = bad.SetReadDeadline(time.Now().Add(5 * time.Second))
			f, err := frame.NewReader(bad).Next()
			if err != nil || f.Type != frame.TypeError {
				t.Fatalf("a stream of an unknown family got %v %v, want an Error frame", f.Type, err)
			}
			if _, err := OpenStream(ctx, c, StreamOpen{Family: 99}, nil); err != ErrUnknownFamily {
				t.Fatalf("opening an unknown family: %v", err)
			}
		})
	}
}

type echoRun struct {
	p95, p99         time.Duration
	queue50, queue95 time.Duration
	bulkBytes        int64
	dur              time.Duration
}

func waitAt(before, after [linkshim.WaitBuckets]int64, pct int64) time.Duration {
	var n [linkshim.WaitBuckets]int64
	var total int64
	for i := range n {
		n[i] = after[i] - before[i]
		total += n[i]
	}
	var seen int64
	for i, c := range n {
		seen += c
		if seen*100 >= total*pct {
			return time.Duration(i) * time.Millisecond
		}
	}
	return 0
}

func downWaits(sh *linkshim.Shim) (w [linkshim.WaitBuckets]int64) {
	for i := range w {
		w[i] = sh.Stats.DownWait[i].Load()
	}
	return w
}

func queueFull(sh *linkshim.Shim, limit time.Duration) bool {
	for i := int(limit * 9 / 10 / time.Millisecond); i < linkshim.WaitBuckets; i++ {
		if sh.Stats.DownWait[i].Load() > 0 {
			return true
		}
	}
	return false
}

func queueDrained(sh *linkshim.Shim, limit time.Duration, from [linkshim.WaitBuckets]int64) bool {
	for i := range int(limit / 10 / time.Millisecond) {
		if sh.Stats.DownWait[i].Load() > from[i] {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s in 20s", what)
		}
		<-tick.C
	}
}

func waitSteady(t *testing.T, sh *linkshim.Shim, p *Pacer, limit time.Duration) {
	t.Helper()
	if p == nil {
		waitFor(t, "the unpaced bulk lane did not fill the bottleneck queue", func() bool { return queueFull(sh, limit) })
		return
	}
	waitFor(t, "the pacer did not leave startup", func() bool { return !p.Stats().Startup })
	from := downWaits(sh)
	waitFor(t, "the bottleneck queue did not drain after the pacer left startup", func() bool { return queueDrained(sh, limit, from) })
}

func keysUnderBulk(t *testing.T, quic, bulk, paced, accepted bool, dur time.Duration) echoRun {
	t.Helper()
	prof := linkshim.Profile{Delay: 25 * time.Millisecond, Rate: 20e6, Queue: 50 * time.Millisecond}
	c, s, sh := pairShim(t, quic, prof)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var p *Pacer
	if bulk && paced {
		p = NewPacer(s.RTTStats)
	}
	fill := func(st io.Writer) {
		chunk := make([]byte, 16<<10)
		for ctx.Err() == nil {
			if _, err := st.Write(chunk); err != nil {
				return
			}
		}
	}
	go func() {
		for {
			open, st, err := AcceptStream(ctx, s)
			if err != nil {
				return
			}
			if frame.Family(open.Family) == frame.FamilyLinkBulk {
				go fill(PaceStream(st, p))
				continue
			}
			go func() { _, _ = io.Copy(st, st) }()
		}
	}()
	var got atomic.Int64
	drain := func(st io.Reader) {
		buf := make([]byte, 64<<10)
		for {
			n, err := st.Read(buf)
			got.Add(int64(n))
			if err != nil {
				return
			}
		}
	}
	switch {
	case bulk && accepted:
		go func() {
			st, err := OpenStream(ctx, c, StreamOpen{Family: uint32(frame.FamilyLinkBulk)}, nil)
			if err != nil {
				return
			}
			drain(st)
		}()
	case bulk:
		go func() {
			st, err := OpenStream(ctx, s, StreamOpen{Family: uint32(frame.FamilyTransfer), Transfer: 1}, p)
			if err != nil {
				return
			}
			fill(st)
		}()
		go func() {
			_, st, err := AcceptStream(ctx, c)
			if err != nil {
				return
			}
			drain(st)
		}()
	}
	in, err := OpenStream(ctx, c, StreamOpen{Family: uint32(frame.FamilyInput), Pane: "p"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bulk {
		waitSteady(t, sh, p, prof.Queue)
	}
	from := got.Load()
	waits := downWaits(sh)
	start := time.Now()
	var lat []time.Duration
	key := make([]byte, 8)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	_ = in.SetReadDeadline(time.Now().Add(dur + 10*time.Second))
	for i := uint64(0); time.Since(start) < dur; i++ {
		<-tick.C
		binary.BigEndian.PutUint64(key, i)
		at := time.Now()
		if _, err := in.Write(key); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(in, key); err != nil {
			t.Fatal(err)
		}
		lat = append(lat, time.Since(at))
	}
	end := downWaits(sh)
	slices.Sort(lat)
	return echoRun{
		queue50:   waitAt(waits, end, 50),
		queue95:   waitAt(waits, end, 95),
		p95:       lat[len(lat)*95/100],
		p99:       lat[len(lat)*99/100],
		bulkBytes: got.Load() - from,
		dur:       time.Since(start),
	}
}

// The bulk lane pacer keeps keystrokes near the idle round trip while a
// transfer fills the rest of the link. Without the pacer the transfer fills
// the bottleneck queue, which is the negative control.
//
// A keystroke echo waits behind the bulk bytes queued at the bottleneck, so
// the test reads that wait as the link itself counts it, and compares the
// paced run with the unpaced one of the same test.
//
// The pacer probes past the link's rate and cuts when the queue shows, so
// for a moment in each cycle the queue rises. How high it rises depends on
// how late the scheduler runs the endpoints, so the tail is not a fixed
// number on a loaded runner. The median is the queue the pacer keeps, and it
// must be a small part of the full queue, which the unpaced tail shows. The
// paced tail must stay under the unpaced tail, so the paced bulk never fills
// the queue.
//
// Each carrier runs it, because each gives the pacer a different RTT feed:
// QUIC a sample per ack, the TCP carrier a ping sample about once per round
// trip while bulk data flows.
//
// Each lane is measured once it has left its start, with the same signals on
// both carriers. The unpaced lane is steady once a wait at the bottleneck
// comes within a tenth of the queue cap. A drop count would not do: the shim
// stalls a TCP sender at the cap and never drops. The paced lane is steady
// once the pacer leaves startup and then a wait falls under a tenth of the
// cap. On TCP the startup overshoot sits in the kernel socket buffers and
// drains through a full queue after the pacer has cut, so the pacer state
// alone would measure that overshoot.
func TestE2EPacedBulkKeepsKeystrokesFast(t *testing.T) {
	if testing.Short() {
		t.Skip("a timing test of 40 seconds")
	}
	for _, quic := range []bool{true, false} {
		t.Run(map[bool]string{true: "quic", false: "tcp"}[quic], func(t *testing.T) {
			pacedKeysFast(t, quic, false)
		})
	}
}

// A host link stream of the bulk family is opened by the client, and the
// server paces what it writes back. The same bound holds for that direction.
func TestE2EPacedAcceptedBulkKeepsKeystrokesFast(t *testing.T) {
	if testing.Short() {
		t.Skip("a timing test of 40 seconds")
	}
	for _, quic := range []bool{true, false} {
		t.Run(map[bool]string{true: "quic", false: "tcp"}[quic], func(t *testing.T) {
			pacedKeysFast(t, quic, true)
		})
	}
}

func pacedKeysFast(t *testing.T, quic, accepted bool) {
	const dur = 6 * time.Second
	unpaced := keysUnderBulk(t, quic, true, false, accepted, dur)
	paced := keysUnderBulk(t, quic, true, true, accepted, dur)
	t.Logf("keystroke p95: unpaced %v, paced %v", unpaced.p95, paced.p95)
	t.Logf("bottleneck wait p50: unpaced %v, paced %v", unpaced.queue50, paced.queue50)
	t.Logf("bottleneck wait p95: unpaced %v, paced %v", unpaced.queue95, paced.queue95)
	t.Logf("bulk: unpaced %d bytes, paced %d bytes", unpaced.bulkBytes, paced.bulkBytes)
	if unpaced.queue95 < 25*time.Millisecond {
		t.Fatalf("control failed: unpaced bulk waited %v at the bottleneck at p95, so the link did not queue", unpaced.queue95)
	}
	if paced.queue50 > unpaced.queue95/4 {
		t.Fatalf("paced bulk held keystrokes %v behind the bottleneck queue at p50, against a full queue of %v", paced.queue50, unpaced.queue95)
	}
	if paced.queue95 >= unpaced.queue95 {
		t.Fatalf("paced bulk filled the bottleneck queue: %v at p95, against %v unpaced", paced.queue95, unpaced.queue95)
	}
	if paced.bulkBytes < unpaced.bulkBytes/2 {
		t.Fatalf("the pacer starved the transfer: %d bytes against %d unpaced", paced.bulkBytes, unpaced.bulkBytes)
	}
}

// Several bulk streams share the link, and the route gets longer while they
// send. They must keep the link, and must not blame the queue of each other on
// the path: then each would let the queue grow, and keystrokes would wait
// behind it.
func TestE2EBulkStreamsKeepALongerRoute(t *testing.T) {
	if testing.Short() {
		t.Skip("a timing test of 15 seconds")
	}
	const rate = 40e6
	prof := linkshim.Profile{Delay: 6 * time.Millisecond, Rate: rate, Queue: 30 * time.Millisecond}
	c, s, sh := pairShim(t, true, prof)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got atomic.Int64
	for i := range uint64(4) {
		go func() {
			_, st, err := AcceptStream(ctx, c)
			if err != nil {
				return
			}
			buf := make([]byte, 64<<10)
			for {
				n, err := st.Read(buf)
				got.Add(int64(n))
				if err != nil {
					return
				}
			}
		}()
		go func() {
			st, err := OpenStream(ctx, s, StreamOpen{Family: uint32(frame.FamilyTransfer), Transfer: i + 1}, PacerFor(s))
			if err != nil {
				return
			}
			chunk := make([]byte, 64<<10)
			for ctx.Err() == nil {
				if _, err := st.Write(chunk); err != nil {
					return
				}
			}
		}()
	}
	waitFor(t, "the streams did not fill half the link", func() bool { return got.Load() > rate/8/2 })
	prof.Delay = 10 * time.Millisecond
	sh.Shape(prof, prof)
	at := time.Now()
	waitFor(t, "the streams did not send for 5 seconds", func() bool { return time.Since(at) > 5*time.Second })
	from, waits, at := got.Load(), downWaits(sh), time.Now()
	waitFor(t, "the streams did not send for 8 seconds", func() bool { return time.Since(at) > 8*time.Second })
	carried := float64(got.Load()-from) / time.Since(at).Seconds() / (rate / 8)
	wait := waitAt(waits, downWaits(sh), 50)
	st, ok := PacerStatsFor(s)
	t.Logf("%.0f%% of the link, bottleneck wait p50 %v, slack %v", 100*carried, wait, st.Slack)
	if !ok {
		t.Fatal("no state for the bulk streams while they send")
	}
	if carried < 0.5 {
		t.Fatalf("the streams carry %.0f%% of the link after the route got longer", 100*carried)
	}
	if wait > prof.Queue/2 {
		t.Fatalf("the streams keep a queue of %v", wait)
	}
}
