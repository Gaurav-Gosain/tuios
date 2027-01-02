package app

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestCockpitRowIndexAndSortParity verifies that indexed inbox lookups,
// childrenWaitingCounts, in-place agentsSort, and double-buffered cockpitRows
// match the reference algorithms across randomized states.
func TestCockpitRowIndexAndSortParity(t *testing.T) {
	rng := rand.New(rand.NewPCG(26, 77))
	m := &OS{}
	kinds := []string{
		session.AttentionAsk,
		session.AttentionPlan,
		session.AttentionApproval,
		session.AttentionQuestion,
		session.AttentionFinished,
	}
	for i := range 30 {
		winID := fmt.Sprintf("w-%d", rng.IntN(12))
		k := kinds[rng.IntN(len(kinds))]
		it := session.AttentionItem{
			ID:      fmt.Sprintf("it-%d", i),
			Window:  winID,
			Kind:    k,
			Summary: fmt.Sprintf("sum-%d", i),
			Stale:   rng.IntN(5) == 0,
		}
		if rng.IntN(4) == 0 {
			it.Host = "remote"
		}
		if k == session.AttentionApproval && rng.IntN(2) == 0 {
			it.Risk = []string{"rm"}
		}
		if rng.IntN(3) == 0 {
			it.Root = &session.PaneRef{Window: fmt.Sprintf("w-%d", rng.IntN(12))}
		}
		if rng.IntN(6) == 0 {
			it.WithParentUntil = time.Now().Add(time.Minute).UnixNano()
		}
		m.Inbox.Items = append(m.Inbox.Items, it)
	}

	askMap, wordMap := m.paneInboxMaps()
	for i := range 15 {
		wid := fmt.Sprintf("w-%d", i)
		for _, msg := range []string{"", "existing"} {
			gotM, gotK := paneAskNoteFrom(askMap, wordMap, wid, msg, "orig")
			wantM, wantK := m.paneAskNote(wid, msg, "orig")
			if gotM != wantM || gotK != wantK {
				t.Fatalf("askNote(%q,%q)=(%q,%q) want (%q,%q)", wid, msg, gotM, gotK, wantM, wantK)
			}
		}
	}

	counts := m.childrenWaitingCounts()
	for _, host := range []string{"", "remote"} {
		for i := range 15 {
			e := sidebarAgentEntry{Host: host, WindowID: fmt.Sprintf("w-%d", i)}
			got := 0
			if counts != nil {
				got = counts[host+"\x00"+e.WindowID]
			}
			want := m.childrenWaiting(e)
			if got != want {
				t.Fatalf("childrenWaiting(%q,%q)=%d want %d", host, e.WindowID, got, want)
			}
		}
	}

	states := []string{"needs_input", "working", "done", "idle"}
	base := make([]sidebarAgentEntry, 60)
	for i := range base {
		base[i] = sidebarAgentEntry{
			SessionID:    fmt.Sprintf("s-%d", rng.IntN(5)),
			SessionLabel: fmt.Sprintf("S%d", rng.IntN(5)),
			WindowID:     fmt.Sprintf("w-%03d", i),
			Title:        fmt.Sprintf("Agent %02d", rng.IntN(20)),
			State:        states[rng.IntN(len(states))],
			DoneSeen:     rng.IntN(2) == 0,
			StateAt:      int64(rng.IntN(1000)),
		}
	}
	for by := range agentsSortCount {
		for _, q := range []string{"", "Agent 1"} {
			m.Inbox.agents.sort = by
			m.Inbox.agents.query = q
			got := m.agentsSort(slices.Clone(base))
			ref := slices.Clone(base)
			sort.SliceStable(ref, func(a, b int) bool {
				x, y := &ref[a], &ref[b]
				if q != "" {
					if c := cmp.Compare(agentSearchTier(q, *x), agentSearchTier(q, *y)); c != 0 {
						return c < 0
					}
				}
				switch by {
				case agentsSortName:
					return strings.ToLower(x.Title) < strings.ToLower(y.Title)
				case agentsSortRecent:
					return y.StateAt < x.StateAt
				case agentsSortSession:
					return agentSessionWords(*x) < agentSessionWords(*y)
				}
				gx, gy := sidebarAgentGroup(x.State, x.DoneSeen), sidebarAgentGroup(y.State, y.DoneSeen)
				if gx != gy {
					return gx < gy
				}
				return x.StateAt < y.StateAt
			})
			for i := range got {
				if got[i].WindowID != ref[i].WindowID {
					t.Fatalf("agentsSort(by=%d, q=%q)[%d]=%s want %s", by, q, i, got[i].WindowID, ref[i].WindowID)
				}
			}
		}
	}

	os200 := benchAgents200OS(t)
	for round := range 5 {
		os200.Windows[round].AgentStateAt++
		os200.Inbox.Gen++
		rows := os200.cockpitRows()
		ref := os200.buildCockpitRows(nil, os200.cockpitList(), time.Now())
		if len(rows) != len(ref) {
			t.Fatalf("round %d: len(rows)=%d want %d", round, len(rows), len(ref))
		}
		for i := range rows {
			if rows[i].key != ref[i].key || rows[i].kind != ref[i].kind || rows[i].group != ref[i].group || rows[i].lines != ref[i].lines {
				t.Fatalf("round %d row %d: got (%s,%d,%d,%d) want (%s,%d,%d,%d)",
					round, i, rows[i].key, rows[i].kind, rows[i].group, rows[i].lines,
					ref[i].key, ref[i].kind, ref[i].group, ref[i].lines)
			}
		}
	}
}

func TestCockpitRebuildDoesNotRetainOldRowKeySlabs(t *testing.T) {
	runtime.GC()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	m := &OS{}
	list := make([]sidebarAgentEntry, 1024)
	for i := range list {
		list[i] = sidebarAgentEntry{
			Host:      "host-alpha",
			SessionID: "sess-alpha",
			WindowID:  fmt.Sprintf("win-%04d", i),
			Title:     fmt.Sprintf("Agent %04d", i),
			State:     "working",
		}
	}
	now := time.Now()
	for frame := range 256 {
		list[0].WindowID = fmt.Sprintf("win-frame-%03d", frame)
		m.Inbox.ck.rowKeys = buildAgentRowKeys(m.Inbox.ck.rowKeys, list)
		m.ckSeeAgents(list, m.Inbox.ck.rowKeys)
		m.ckHoldGroup(m.Inbox.ck.rowKeys[0][2:], 0, now)
	}
	m.Inbox.ck.rowKeys = nil
	list = nil

	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(m.Inbox.ck.seen)
	runtime.KeepAlive(m.Inbox.ck.placed)

	if len(m.Inbox.ck.seen) != 1279 {
		t.Fatalf("seen count = %d, want 1279", len(m.Inbox.ck.seen))
	}
	if after.HeapAlloc > before.HeapAlloc && after.HeapAlloc-before.HeapAlloc > 2<<20 {
		t.Fatalf("seen/placed retained %d bytes across 256 frames", after.HeapAlloc-before.HeapAlloc)
	}
}
