package federation

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPaneReaderStopsWhenFailureWins(t *testing.T) {
	p := &paneCalls{lines: make(chan []byte, 1), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	left := make(chan error, 1)
	go func() {
		_, err := p.call(ctx, "read-dir", nil)
		left <- err
	}()
	<-p.lines
	cancel()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	answer := p.waiting[0].answer
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.read(bufio.NewReader(r))
	}()
	if _, err := io.WriteString(w, `{"id":1,"result":"`+strings.Repeat("a", 3<<20)+"\"}\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	p.fail()
	w.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		<-answer
		t.Fatal("The reader blocked on a second answer after the caller left")
	}
}

type paneHost struct {
	m      *Manager
	refuse atomic.Bool
	hang   chan struct{}
	stuck  atomic.Bool
	held   chan struct{}
	inside chan struct{}
	mu     sync.Mutex
	order  map[string][]string
}

func newPaneHost(t *testing.T) *paneHost {
	h := &paneHost{hang: make(chan struct{}), held: make(chan struct{}), inside: make(chan struct{}, 1), order: map[string][]string{}}
	stub := startStubDaemon(t, func(verb string, params json.RawMessage) (any, *RemoteError) {
		switch verb {
		case "hello":
			return Handshake{Protocol: 1, MinProtocol: 1, DaemonVersion: "1.0.0"}, nil
		case "slow":
			h.inside <- struct{}{}
			<-h.held
			return map[string]any{}, nil
		}
		if h.stuck.Load() {
			<-h.hang
		}
		if h.refuse.Load() {
			return nil, &RemoteError{Code: "too_many_connections", Message: "full"}
		}
		var p struct{ Pane, Size string }
		_ = json.Unmarshal(params, &p)
		if p.Pane == "gone" {
			return nil, &RemoteError{Code: "unknown_pane", Message: "no such pane"}
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		h.order[p.Pane] = append(h.order[p.Pane], p.Size)
		return map[string]any{"pane": p.Pane, "size": p.Size}, nil
	})
	t.Cleanup(func() { close(h.hang) })
	opts := testOptions(proxyDialer(t, stub))
	opts.CallTimeout = 10 * time.Second
	h.m = managerFor(t, opts, Host{Name: "build", Addr: "unused"})
	if r := h.m.Reports(t.Context())[0]; r.Status != StatusUp {
		t.Fatalf("not up: %+v", r)
	}
	return h
}

func (h *paneHost) holdTheLine(t *testing.T) (release func()) {
	var wg sync.WaitGroup
	wg.Go(func() {
		if _, err := h.m.Call(t.Context(), "build", "slow", nil); err != nil {
			t.Errorf("the slow call failed: %v", err)
		}
	})
	<-h.inside
	return func() { h.held <- struct{}{}; wg.Wait() }
}

func (h *paneHost) resizeAll(ctx context.Context, t *testing.T, panes, sizes int) {
	var wg sync.WaitGroup
	for i := range panes {
		wg.Go(func() {
			for k := range sizes {
				pane, size := fmt.Sprint("p", i), fmt.Sprint(k)
				raw, err := h.m.Call(ctx, "build", "resize-pane", map[string]any{"pane": pane, "size": size})
				var got struct{ Pane, Size string }
				if err != nil || json.Unmarshal(raw, &got) != nil || got.Pane != pane || got.Size != size {
					t.Errorf("pane %s size %s: got %s, %v", pane, size, raw, err)
				}
			}
		})
	}
	wg.Wait()
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range panes {
		list := h.order[fmt.Sprint("p", i)]
		if len(list) == 0 || list[len(list)-1] != fmt.Sprint(sizes-1) {
			t.Errorf("pane %d ends with the sizes %v", i, list)
		}
	}
}

// TestPaneCallsPassASlowCall: the resizes of 40 panes are answered while a
// slow call holds the first line to the host, each with its own answer.
//
// The ways this can fail, written down first:
//   - an answer goes to another pane
//   - a pane ends with an old size
//   - an error of the host is taken for a broken line
//   - a line that the host refuses, or that hangs, loses its calls
func TestPaneCallsPassASlowCall(t *testing.T) {
	h := newPaneHost(t)
	release := h.holdTheLine(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	h.resizeAll(ctx, t, 40, 5)
	_, err := h.m.Call(ctx, "build", "pane-cwd", map[string]any{"pane": "gone"})
	if remote, ok := errors.AsType[*RemoteError](err); !ok || remote.Code != "unknown_pane" {
		t.Errorf("a pane that is gone gave %v, want unknown_pane", err)
	}
	if h.m.link("build").paneLine() == nil {
		t.Error("ASSERTION: an error of the host broke the line")
	}
	release()
}

// TestPaneCallsFallBack: when the host refuses the second line, the calls wait
// for the first one as they always did.
func TestPaneCallsFallBack(t *testing.T) {
	h := newPaneHost(t)
	release := h.holdTheLine(t)
	h.refuse.Store(true)
	line := h.m.link("build").paneLine()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.resizeAll(t.Context(), t, 20, 2)
	}()
	<-line.done
	if h.m.link("build").paneLine() != nil {
		t.Error("ASSERTION: a second line opened right after the refused one")
	}
	h.refuse.Store(false)
	release()
	<-done
}

// TestPaneCallsLeaveAHungLine: a call that gives up on a line that hangs sends
// the calls behind it to the first line.
func TestPaneCallsLeaveAHungLine(t *testing.T) {
	h := newPaneHost(t)
	release := h.holdTheLine(t)
	h.stuck.Store(true)
	line := h.m.link("build").paneLine()
	short, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() { h.resizeAll(t.Context(), t, 10, 2) })
	wg.Go(func() {
		if _, err := h.m.Call(short, "build", "pane-ports", map[string]any{"pane": "p0"}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v, want the deadline", err)
		}
	})
	<-line.done
	h.stuck.Store(false)
	release()
	wg.Wait()
}

func TestCanceledPaneCallStaysLocal(t *testing.T) {
	p := &paneCalls{lines: make(chan []byte, 1), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := p.call(ctx, "resize-pane", map[string]any{"pane": "p1"})
	if !errors.Is(err, context.Canceled) || len(p.lines) != 0 || len(p.waiting) != 0 {
		t.Fatalf("Canceled resize left %d requests and %d waiters, error %v", len(p.lines), len(p.waiting), err)
	}
}
