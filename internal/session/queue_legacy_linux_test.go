package session

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func legacyPane(t *testing.T) *codexQueueTest {
	h := newCodexQueueTest(t)
	rp := h.p.pty.(*remotePane)
	rp.fg.argv = []string{"tuios", "agent-proto", "--protocol", "codex", "--harness", "codex", "--", "codex"}
	h.d.attention, _ = recordingAttention()
	h.connect()
	return h
}

func TestCodexQueueLegacyStall(t *testing.T) {
	for _, mode := range []string{"lost-enter", "busy-at-enter", "changed-adapter", "handoff", "dismissed", "full"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := legacyPane(t)
				a := h.d.attention
				if mode == "full" {
					a.mu.Lock()
					for i := range attentionMaxItems {
						a.upsertLocked(AttentionItem{Kind: AttentionQuestion, Session: h.s.Name(), Window: fmt.Sprint(i), Summary: "Which file?"})
					}
					a.mu.Unlock()
				}
				const body = "private queued prompt"
				id := h.queueShell(body)
				paste := nextCodexEvent(t, h.wire)
				if paste != bracketedPasteStart+body+bracketedPasteEnd {
					t.Fatalf("wrong paste %q", paste)
				}
				h.feed(paste)
				h.screen.until(t, "> "+body)
				paintPane(t, h.p, "> "+body)
				switch mode {
				case "handoff":
					h.d.queue.shut(time.Millisecond)
					data := h.d.queue.handoffState()
					if !needsLegacyQueue(data.Sent) || !LocalHandoffAccepts("").LegacyQueue || len(data.Panes) != 1 || !data.Panes[0].Entries[0].Stalled {
						t.Fatal("unguarded mixed update")
					}
					next := newCodexQueuePane(t, h.s.ID)
					paintPane(t, next.p, "> "+body)
					next.d.attention, _ = recordingAttention()
					next.d.queue.restore(data)
					next.d.resumeQueues()
					next.d.deliverQueued("pane")
					synctest.Wait()
					next.requireIDs(id)
					if len(next.wire) != 0 || len(next.d.attention.items) != 1 {
						t.Fatal("replayed or lost in-flight paste")
					}
				case "busy-at-enter":
					if err := h.Report(t.Context(), "working", "", "", ""); err != nil {
						t.Fatal(err)
					}
				case "changed-adapter":
					rp := h.p.pty.(*remotePane)
					rp.mu.Lock()
					rp.fg.argv[4] = "--queue-tickets"
					rp.mu.Unlock()
				default:
					if got := nextCodexEvent(t, h.wire); got != "\r" {
						t.Fatalf("unexpected Enter %q", got)
					}
				}
				if got := nextCodexEvent(t, h.done); got != PromptStalled {
					t.Fatal(got)
				}
				h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventAgentState, Window: "pane", State: "working"})
				h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventAgentState, Window: "pane", State: "done"})
				h.d.deliverQueued("pane")
				time.Sleep(30 * time.Second)
				synctest.Wait()
				h.noStart()
				h.requireIDs(id)
				h.refuseCancel(id)
				check := func(h *codexQueueTest) {
					h.requireIDs(id)
					ans := h.d.promptAnswer(h.s, id, "")
					rows, err := h.d.verbListQueued(nil, mustJSON(map[string]string{"session": h.s.Name(), "window": "pane"}))
					if err != nil || !strings.Contains(fmt.Sprint(rows), legacyDraft) || !strings.Contains(ans.Note, legacyDraft) || ans.Prompt.Taken || len(h.wire) != 0 {
						t.Fatalf("queue=%v answer=%+v writes=%d", rows, ans, len(h.wire))
					}
					t.Logf("queue=%v read-agent=%s writes=%d", rows, ans.Note, len(h.wire))
				}
				check(h)
				if mode == "full" {
					if len(a.items) != attentionMaxItems || len(a.pendingWarnings) != 1 || a.pendingWarnings[0].Queued != id {
						t.Fatal("wrong overflow")
					}
					a.mu.Lock()
					a.closeLocked("1", AttentionClosedResolved)
					a.mu.Unlock()
				}
				notices, _, _ := a.list(attentionQuery{kinds: map[string]bool{AttentionNotice: true}})
				if len(notices) != 1 || notices[0].Summary != legacyDraft || !strings.Contains(notices[0].Name, "[pane]") || notices[0].Queued != id {
					t.Fatal("wrong warning", notices)
				}
				t.Logf("Inbox=%+v", notices[0])
				if mode == "dismissed" {
					if _, ok := a.dismiss(notices[0].ID); !ok {
						t.Fatal("dismissal failed")
					}
				}
				prior := h
				for generation := 1; generation <= 2; generation++ {
					prior.d.queue.shut(time.Second)
					data := prior.d.queue.handoffState()
					store := prior.d.attention
					store.mu.Lock()
					inherited := store.encodeLocked()
					store.mu.Unlock()
					next := newCodexQueuePane(t, h.s.ID)
					paintPane(t, next.p, "> "+body)
					next.d.attention, _ = recordingAttention()
					live := func(string, string) bool { return true }
					next.d.attention.loadKeeping("", live, live, inherited)
					next.d.queue.restore(data)
					next.d.resumeQueues()
					next.d.deliverQueued("pane")
					time.Sleep(15 * time.Second)
					synctest.Wait()
					check(next)
					items, _, _ := next.d.attention.list(attentionQuery{kinds: map[string]bool{AttentionNotice: true}})
					if mode == "dismissed" && len(items) != 0 || mode != "dismissed" && len(items) != 1 {
						t.Fatalf("generation %d notices=%v", generation, items)
					}
					p, ok := next.d.queue.sent.get(id)
					if !ok || !p.Position.legacy() || !p.Stalled || !next.d.needsQueueReceipts() {
						t.Fatal("wrong recovery", p)
					}
					t.Logf("handoff=%d legacy=%t notices=%d", generation, p.Position.legacy(), len(items))
					prior = next
				}
				if mode == "lost-enter" {
					h.feed("\r")
					h.accept(h.request("turn/start", body), "manual")
					h.finish("manual", "answer")
					time.Sleep(2 * time.Second)
					synctest.Wait()
					h.requireIDs()
					items, _, _ := a.list(attentionQuery{kinds: map[string]bool{AttentionNotice: true}})
					if !h.d.promptAnswer(h.s, id, "").Prompt.Taken || needsLegacyQueue(h.d.queue.sent.handoff()) || len(items) != 0 {
						t.Fatal("missed the matching turn", items, h.d.queue.sent.handoff())
					}
					if err := matchCodexStarts(shutdownStarts(t, h), codexStart{0, 3, body, "manual"}); err != nil {
						t.Fatal(err)
					}
				} else if err := matchCodexStarts(shutdownStarts(t, h)); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

type legacySilent struct{ *codexQueueTest }

func (r legacySilent) ReportActivity(_ context.Context, a agentproto.Activity) error {
	r.records <- a
	return nil
}

func TestCodexQueueLegacyNoReceipt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newCodexQueueTest(t)
		rp := h.p.pty.(*remotePane)
		rp.fg.argv = []string{"tuios", "agent-proto", "--protocol", "codex", "--", "codex"}
		h.d.attention, _ = recordingAttention()
		h.connectWith(func(in, replies io.Reader, out io.Writer) (func(context.Context) int, <-chan struct{}) {
			a := &agentproto.Session{In: in, Out: h.screen, Events: agentproto.NewEvents(), Reporter: legacySilent{h}}
			a.Agent = agentproto.NewCodex(replies, out, "test", a.Emit)
			return a.Run, a.Agent.Done()
		})
		const text = "legacy without confirmation"
		id := h.enqueue(text)
		h.feed(nextCodexEvent(t, h.wire))
		h.feed(nextCodexEvent(t, h.wire))
		h.accept(h.request("turn/start", text), "sent")
		end := h.finish("sent", "only once")
		if got := nextCodexEvent(t, h.done); got != PromptStalled {
			t.Fatal("state change counted as a receipt", got)
		}
		rp.mu.Lock()
		rp.fg.argv[4] = "--queue-tickets"
		rp.mu.Unlock()
		h.d.deliverQueued("pane")
		h.d.noteProtocolTurn("pane", end.Turn, h.pid+1)
		time.Sleep(30 * time.Second)
		synctest.Wait()
		h.requireIDs(id)
		if h.d.promptAnswer(h.s, id, "").Prompt.Taken || len(h.wire) != 0 {
			t.Fatal("false confirmation or retry")
		}
		if err := matchCodexStarts(shutdownStarts(t, h), codexStart{0, 3, text, "sent"}); err != nil {
			t.Fatal(err)
		}
	})
}
