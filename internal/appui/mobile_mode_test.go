package appui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestMobileTerminalRequests counts the requests during two minutes on one connection.
func TestMobileTerminalRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stub := newStubDaemon()
		r := dc.NewRemote(stub, "mobile")
		defer r.Close()
		m := NewMobileModel(r, nil)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go m.Watch(ctx)
		synctest.Wait()
		if !m.State().Fresh() || len(m.State().Agents) != 1 {
			t.Fatalf("start: %+v", m.State())
		}
		for _, only := range []bool{false, true} {
			m.SetOnlyTerminals(only)
			synctest.Wait()
			if !m.State().Fresh() || len(m.State().Sessions) != 1 {
				t.Fatal("no session after subscribe")
			}
			stub.resetCounts()
			for i := range 12 {
				stub.emit(fmt.Sprintf(`{"seq":%d,"type":"agent-state","session":"s0","window":"w1","state":"working"}`, 2*i+1))
				synctest.Wait()
				if i%3 == 0 {
					stub.emit(fmt.Sprintf(`{"seq":%d,"type":"window-retitled","session":"s0","window":"w1","title":"log %d"}`, 2*i+2, i))
					synctest.Wait()
				}
				if i == 6 {
					if err := m.Refresh(); err != nil {
						t.Fatal(err)
					}
				}
				time.Sleep(5 * time.Second)
			}
			synctest.Wait()
			stub.mu.Lock()
			calls := maps.Clone(stub.calls)
			stub.mu.Unlock()
			t.Logf("Only terminals %t, 60 seconds: %v", only, calls)
			if calls["list-sessions"] != 1 || calls["list-hosts"] != 1 || m.State().PanesMark("s0") <= m.State().Opened {
				t.Fatalf("terminal updates: %v", calls)
			}
			if only && (len(calls) != 2 || len(m.State().Agents) != 0) || !only && (calls["list-agents"] != 17 || calls["list-attention"] != 1) {
				t.Fatalf("agent calls: %v", calls)
			}
		}
		m.SetOnlyTerminals(false)
		synctest.Wait()
		if len(m.State().Agents) != 1 || stub.count("subscribe") != 1 {
			t.Fatal("did not resubscribe and read agents")
		}
	})
}

// TestMobileDisabledMachine checks both replies that can say the machine has no agent features.
func TestMobileDisabledMachine(t *testing.T) {
	for _, verb := range []string{"list-agents", "list-attention"} {
		s := &zzStub{calls: map[string]int{}, failAll: verb, failCode: "agents_disabled"}
		r := dc.NewRemote(s, "mobile")
		defer r.Close()
		m := NewMobileModel(r, nil)
		if err := m.Refresh(); err != nil {
			t.Fatal(err)
		}
		if !m.State().AgentsDisabled || m.State().Err != "" {
			t.Fatalf("state: %+v", m.State())
		}
		m.Narrow(true)
		ctx, cancel := context.WithCancel(t.Context())
		_, types := m.watchTypes(ctx)
		cancel()
		if !slices.Contains(types, dc.EventWindowCreated) || slices.Contains(types, dc.EventAgentState) || slices.Contains(types, dc.EventTranscript) || slices.Contains(types, dc.EventAttention) || slices.Contains(types, dc.EventTaskChanged) {
			t.Fatal(types)
		}
		if err := m.Refresh(); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		calls := maps.Clone(s.calls)
		s.mu.Unlock()
		if calls["list-agents"] != 2 || calls["list-sessions"] != 2 || calls["list-hosts"] != 2 || verb == "list-agents" && calls["list-attention"] != 0 {
			t.Fatal(calls)
		}
	}
}

// TestMobileFindsAgentsAgain enables agent features on a machine that had them
// off. A refresh by the person finds them on the same connection, and nothing
// asks before that.
func TestMobileFindsAgentsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &zzStub{calls: map[string]int{}, failAll: "list-agents", failCode: "agents_disabled"}
		r := dc.NewRemote(s, "mobile")
		defer r.Close()
		m := NewMobileModel(r, nil)
		if err := m.Refresh(); err != nil || !m.State().AgentsDisabled {
			t.Fatalf("start: %v %+v", err, m.State())
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		wctx, _ := m.watchTypes(ctx)
		s.mu.Lock()
		s.failAll = ""
		s.mu.Unlock()
		if err := m.Read(AllLists); err != nil || !m.State().AgentsDisabled {
			t.Fatalf("an automatic read: %v %+v", err, m.State())
		}
		s.mu.Lock()
		asked := s.calls["list-agents"]
		s.mu.Unlock()
		if asked != 1 {
			t.Fatalf("an automatic read asked for agents: %d calls", asked)
		}
		m.SetOnlyTerminals(true)
		if err := m.Refresh(); err != nil || !m.State().AgentsDisabled {
			t.Fatalf("only terminals: %v %+v", err, m.State())
		}
		m.SetOnlyTerminals(false)
		if err := m.Refresh(); err != nil {
			t.Fatal(err)
		}
		if m.State().AgentsDisabled || wctx.Err() == nil {
			t.Fatalf("the refresh did not turn the agent views on: %+v", m.State())
		}
		if _, types := m.watchTypes(ctx); !slices.Contains(types, dc.EventAgentState) {
			t.Fatalf("the new subscription has no agent events: %v", types)
		}
	})
}

// TestMobileDisabledEvent checks that only a local close changes this connection.
func TestMobileDisabledEvent(t *testing.T) {
	m := NewMobileModel(nil, nil)
	closeEvent := dc.Event{Type: dc.EventAttention, Action: "close", Attention: &dc.AttentionItem{ID: "one", Host: "elsewhere", Closed: dc.AttentionClosedAgentsDisabled}}
	m.Apply(closeEvent)
	if m.State().AgentsDisabled {
		t.Fatal("another machine disabled the local machine")
	}
	closeEvent.Attention.Host = ""
	m.Apply(closeEvent)
	m.SetOnlyTerminals(true)
	m.SetOnlyTerminals(false)
	m.Apply(dc.Event{Type: dc.EventAttention, Attention: &dc.AttentionItem{ID: "stale"}})
	if s := m.State(); !s.AgentsDisabled || len(s.Items) != 0 {
		t.Fatal("a local preference or a late event overrode the machine")
	}
}
