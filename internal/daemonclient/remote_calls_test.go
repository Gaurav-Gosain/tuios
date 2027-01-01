package daemonclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func serveLines(c net.Conn, answer func(verb string) (any, bool)) {
	defer c.Close()
	in := bufio.NewScanner(c)
	for in.Scan() {
		var req struct {
			ID   json.RawMessage `json:"id"`
			Verb string          `json:"verb"`
		}
		_ = json.Unmarshal(in.Bytes(), &req)
		res, ok := answer(req.Verb)
		if !ok {
			return
		}
		data, _ := json.Marshal(map[string]any{"id": req.ID, "result": res})
		if _, err := c.Write(append(data, '\n')); err != nil {
			return
		}
	}
}

type slowDaemon struct {
	mu    sync.Mutex
	opens int
	live  int
	now   int
	most  int
	calls []string
	take  map[string]time.Duration
	cut   map[string]bool
}

func (d *slowDaemon) Open(context.Context, OpenOptions) (net.Conn, error) {
	client, server := net.Pipe()
	d.mu.Lock()
	d.opens++
	d.live++
	n := d.opens
	d.mu.Unlock()
	go func() {
		serveLines(server, func(verb string) (any, bool) {
			if verb == "hello" {
				return map[string]any{"protocol": 1, "version": "test", "instance": "one"}, true
			}
			d.mu.Lock()
			d.now++
			d.most = max(d.most, d.now)
			d.calls = append(d.calls, verb+"@"+strconv.Itoa(n))
			wait, cut := d.take[verb], d.cut[verb]
			d.mu.Unlock()
			time.Sleep(wait)
			d.mu.Lock()
			d.now--
			d.mu.Unlock()
			return map[string]any{}, !cut
		})
		d.mu.Lock()
		d.live--
		d.mu.Unlock()
	}()
	return client, nil
}
func (d *slowDaemon) Status() TransportStatus { return TransportStatus{State: TransportUp} }
func (d *slowDaemon) Caps() Caps              { return 0 }
func (d *slowDaemon) Close() error            { return nil }

func (d *slowDaemon) count() (opens, live, most int, calls []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.opens, d.live, d.most, slices.Clone(d.calls)
}

// TestASlowReadHoldsUpNothing: while one read takes 20 s, another read and a
// change have their answer at once, also while an agent starts. A change waits
// for the change before it.
func TestASlowReadHoldsUpNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &slowDaemon{take: map[string]time.Duration{"file-find": 20 * time.Second, "start-agent": 5 * time.Second, "set-note": 5 * time.Second}}
		r := NewRemote(d, "test")
		took := func(verb string) time.Duration {
			t.Helper()
			t0 := time.Now()
			if err := r.Call(verb, nil, nil); err != nil {
				t.Errorf("%s: %v", verb, err)
			}
			return time.Since(t0)
		}
		if took("send-text"); d.opens != 1 {
			t.Fatalf("%d connections for the first call", d.opens)
		}
		go took("file-find")
		synctest.Wait()
		if a, b := took("list-agents"), took("send-text"); a != 0 || b != 0 {
			t.Errorf("behind a slow read: a read took %s, a change %s", a, b)
		}
		go took("start-agent")
		synctest.Wait()
		if b := took("send-text"); b != 0 {
			t.Errorf("while an agent starts, a change took %s", b)
		}
		go took("set-note")
		synctest.Wait()
		if a := took("list-agents"); a != 0 {
			t.Errorf("behind a slow change, a read took %s", a)
		}
		if b := took("send-text"); b != 5*time.Second {
			t.Errorf("a change took %s behind one of 5 s, want it to wait", b)
		}
		time.Sleep(time.Minute)
		_, _, _, calls := d.count()
		for _, c := range calls {
			if (c[:4] == "send" || c[:4] == "set-") && c[len(c)-2:] != "@1" {
				t.Errorf("a change went on another connection: %v", calls)
			}
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if _, live, _, _ := d.count(); live != 0 {
			t.Errorf("%d connections are open after Close", live)
		}
	})
}

// TestReadsHaveALimit: many reads at once use four connections at most, and two
// stay open after them.
func TestReadsHaveALimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &slowDaemon{take: map[string]time.Duration{"list-agents": time.Second}}
		r := NewRemote(d, "test")
		var wg sync.WaitGroup
		for range 12 {
			wg.Go(func() {
				if err := r.Call("list-agents", nil, nil); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		synctest.Wait()
		if _, live, most, _ := d.count(); most != readsAtOnce || live != keepFree {
			t.Errorf("%d reads at once and %d connections after, want %d and %d", most, live, readsAtOnce, keepFree)
		}
		_ = r.Close()
		synctest.Wait()
	})
}

// TestALostReadMovesTheNextChange: a read that loses its connection means that
// the daemon went away, so the next change does not go out on an old one.
func TestALostReadMovesTheNextChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &slowDaemon{cut: map[string]bool{"list-agents": true}}
		r := NewRemote(d, "test")
		if err := r.Call("send-text", nil, nil); err != nil || r.Instance() != "one" {
			t.Fatal(err, r.Instance())
		}
		if err := r.Call("list-agents", nil, nil); !VerbReplyLost(err) || r.Instance() != "" {
			t.Fatalf("the lost read gave %v, run %q", err, r.Instance())
		}
		if err := r.Call("send-text", nil, nil); err != nil {
			t.Fatal(err)
		}
		if _, _, _, calls := d.count(); !slices.Equal(calls, []string{"send-text@1", "list-agents@2", "send-text@3"}) {
			t.Errorf("calls went out as %v", calls)
		}
		if _, err := r.CallRun("two", "list-hosts", nil, nil); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("another run of the daemon gave %v", err)
		}
		_ = r.Close()
		synctest.Wait()
		if _, live, _, _ := d.count(); live != 0 {
			t.Errorf("%d connections are open after Close", live)
		}
	})
}

// TestReadTogether: reads that go out together each have their own answer, and go
// again on a new connection when the old one had ended. A verb that changes
// something does not go with them.
func TestReadTogether(t *testing.T) {
	d := &slowDaemon{cut: map[string]bool{}}
	r := NewRemote(d, "test")
	defer r.Close()
	reads := func() []*StateRead { return []*StateRead{{Verb: "list-agents"}, {Verb: "list-hosts"}} }
	got := reads()
	if run, err := r.ReadTogether(got); err != nil || run != "one" || string(got[0].Result) != "{}" || string(got[1].Result) != "{}" {
		t.Fatalf("run %q, %v, answers %s and %s", run, err, got[0].Result, got[1].Result)
	}
	_ = r.free[0].conn.Close()
	if _, err := r.ReadTogether(reads()); err != nil {
		t.Errorf("on a connection that had ended: %v", err)
	}
	if opens, _, _, _ := d.count(); opens != 2 {
		t.Errorf("%d connections, want 2", opens)
	}
	if _, err := r.ReadTogether([]*StateRead{{Verb: "list-agents"}, {Verb: "send-text"}}); err == nil {
		t.Error("send-text went with the reads")
	}
	d.mu.Lock()
	d.cut["list-agents"] = true
	d.mu.Unlock()
	if _, err := r.ReadTogether(reads()); !VerbReplyLost(err) || r.Instance() != "" {
		t.Errorf("a lost connection gave %v, run %q", err, r.Instance())
	}
}
