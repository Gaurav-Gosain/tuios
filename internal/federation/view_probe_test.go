package federation

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type countedProbeLink struct {
	silentResumer
	starts   []time.Time
	activity atomic.Uint64
	reply    atomic.Bool
}

func (f *countedProbeLink) OpenStream(ctx context.Context, info StreamOpen) (io.ReadWriteCloser, error) {
	f.starts = append(f.starts, time.Now())
	if !f.reply.Load() {
		return f.silentResumer.OpenStream(ctx, info)
	}
	c, peer := net.Pipe()
	go func() {
		defer peer.Close()
		serveStub(peer, func(string, json.RawMessage) (any, *RemoteError) {
			time.Sleep(800 * time.Millisecond)
			return Handshake{DaemonVersion: "1.2.3"}, nil
		})
	}()
	return c, nil
}

func TestViewProbeSilentHost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		m := New(nil, Options{})
		links := map[string]*countedProbeLink{}
		for _, name := range []string{"far", "next"} {
			l := newLink(Host{Name: name}, m.opts)
			l.set(StatusUp, "", "")
			m.links[name] = &supervised{link: l}
			f := &countedProbeLink{silentResumer: silentResumer{&fakeResumer{done: make(chan struct{})}}}
			links[name] = f
			go l.heartbeat(ctx, streamLinks{StreamLink: f}, nil, func() { t.Error("the probe ended the session") }, newSleepWatch().slept)
		}
		start := time.Now()
		time.Sleep(time.Second)
		synctest.Wait()
		if len(links["far"].starts)+len(links["next"].starts) != 0 {
			t.Fatal("a probe ran at idle")
		}
		m.Probe("far")
		synctest.Wait()
		for range 10 {
			time.Sleep(300 * time.Millisecond)
			m.Probe("far")
		}
		m.Probe("next")
		time.Sleep(2 * time.Second)
		synctest.Wait()
		for name, f := range links {
			l := m.link(name)
			t.Logf("%s at %v: starts %v status %s", name, time.Since(start), f.starts, l.report().Status)
			if len(f.starts) != 1 || l.asked || !l.eagerUntil.IsZero() || f.reconnects.Load() != 0 {
				t.Fatalf("%s: duplicate ping or retry side effect", name)
			}
		}
		if m.link("far").report().Status != StatusReconnecting || m.link("next").report().Status != StatusUp {
			t.Fatal("the view did not learn which host failed after five seconds")
		}
	})
}

func (f *countedProbeLink) LinkActivity() uint64 { return f.activity.Load() }

func TestViewProbeJoinsHeartbeat(t *testing.T) {
	for _, traffic := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m := New(nil, Options{})
			l := newLink(Host{Name: "far"}, m.opts)
			l.set(StatusUp, "", "")
			m.links["far"] = &supervised{link: l}
			f := &countedProbeLink{silentResumer: silentResumer{&fakeResumer{done: make(chan struct{})}}}
			go l.heartbeat(ctx, streamLinks{StreamLink: f}, nil, func() { t.Error("session ended") }, newSleepWatch().slept)
			time.Sleep(DefaultHeartbeat + time.Second)
			synctest.Wait()
			m.Probe("far")
			m.Probe("far")
			if traffic {
				f.activity.Add(1)
			}
			time.Sleep(DefaultHeartbeatTimeout - time.Second)
			synctest.Wait()
			t.Logf("far, traffic %v: at %v, starts %v", traffic, time.Now(), f.starts)
			if len(f.starts) != 1 || l.viewProbe || len(l.probe) != 0 || (l.report().Status == StatusUp) != traffic {
				t.Fatal("the in-flight ping did not settle both requests")
			}
			if traffic {
				time.Sleep(2 * heartbeatRetry)
				synctest.Wait()
				if len(f.starts) != 1 || f.reconnects.Load() != 0 {
					t.Fatal("the stale failure started another ping or reconnect")
				}
			}
		})
	}
}

func TestViewProbeLateReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		m := New(nil, Options{})
		l := newLink(Host{Name: "far"}, m.opts)
		l.set(StatusUp, "", "")
		m.links["far"] = &supervised{link: l}
		f := &countedProbeLink{silentResumer: silentResumer{&fakeResumer{done: make(chan struct{})}}}
		go l.heartbeat(ctx, streamLinks{StreamLink: f}, nil, func() { t.Error("session ended") }, newSleepWatch().slept)
		m.Probe("far")
		time.Sleep(DefaultHeartbeatTimeout)
		synctest.Wait()
		f.reply.Store(true)
		time.Sleep(heartbeatRetry + 400*time.Millisecond)
		synctest.Wait()
		close(f.done)
		time.Sleep(time.Second)
		synctest.Wait()
		m.Probe("far")
		if len(f.starts) != 2 || l.report().Status != StatusReconnecting || len(l.probe) != 0 {
			t.Fatal("a late reply revived a closed link")
		}
	})
}

func TestViewProbeKeepsApproval(t *testing.T) {
	m := New(nil, Options{})
	l := newLink(Host{Name: "far"}, m.opts)
	m.links["far"] = &supervised{link: l}
	l.set(StatusApproval, "", "")
	l.approvalURL = "pending"
	m.Probe("far")
	m.Probe("unknown")
	if len(l.wake) != 0 || len(l.probe) != 0 || l.asked || l.approvalURL != "pending" || !l.eagerUntil.IsZero() {
		t.Fatal("a view requested a sign-in or changed the retry policy")
	}
	l.set(StatusUp, "", "")
	m.Probe("far")
	m.Retry("far")
	view, retry := l.takeProbes()
	if !view || !retry || !l.asked || l.eagerUntil.IsZero() {
		t.Fatal("the view consumed an explicit retry")
	}
}

func TestSSHWaitOnlyForUnansweredInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New(nil, Options{})
		l := newLink(Host{Name: "far"}, m.opts)
		m.links["far"] = &supervised{link: l}
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		carrier := newMux(a, nil, dialerFirstID)
		l.mux = carrier
		l.set(StatusUp, "", "")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _, _ = io.Copy(io.Discard, b) }()
		go l.heartbeat(ctx, carrier, nil, func() { t.Error("early disconnect") }, newSleepWatch().slept)
		m.CheckInput("far")
		time.Sleep(50 * time.Millisecond)
		carrier.lastRead.Store(heartbeatTick())
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if l.report().Status != StatusUp || carrier.nextID != dialerFirstID {
			t.Fatal("probed an answered write")
		}
		m.CheckInput("far")
		time.Sleep(3*time.Second + time.Millisecond)
		synctest.Wait()
		if got := l.report().Status; got != StatusReconnecting {
			t.Errorf("after 3 s: %s", got)
		}
	})
}
