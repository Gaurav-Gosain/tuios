package session

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func TestCodexQueueLegacyExpiry(t *testing.T) {
	for _, n := range []int{255, 256, 257} {
		for _, phase := range []string{"draft", "late"} {
			t.Run(fmt.Sprintf("%s/%d", phase, n), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h := legacyPane(t)
					q := &h.d.queue
					const body = "ember-94"
					prior := agentproto.TurnRecord{Key: "prior", Conversation: "local", Question: body, Stop: agentproto.StopFinished}
					h.d.noteProtocolTurn("pane", &prior, h.pid)
					if phase == "draft" {
						paintPane(t, h.p, "> personal")
					}
					id := h.queueShell(body)
					if phase == "draft" {
						h.fillPromptHistory(n)
						time.Sleep(3 * time.Second)
						synctest.Wait()
						if len(h.wire) != 0 {
							t.Fatal("typed over a draft")
						}
						paintPane(t, h.p, "> \x1b[2mtype a prompt\x1b[0m")
						wake := h.p.draftWatch.Load()
						if wake == nil {
							t.Fatal("the queue did not watch the draft")
						}
						(*wake)()
					}
					paste := nextCodexEvent(t, h.wire)
					if paste != bracketedPasteStart+body+bracketedPasteEnd {
						t.Fatalf("wrong paste %q", paste)
					}
					h.feed(paste)
					h.screen.until(t, "> "+body)
					paintPane(t, h.p, "> "+body)
					if nextCodexEvent(t, h.wire) != "\r" {
						t.Fatal("missing Enter")
					}
					if phase == "late" {
						if nextCodexEvent(t, h.done) != PromptStalled {
							t.Fatal("turn confirmed without Enter")
						}
						h.fillPromptHistory(n)
					}
					expired := n >= sentPromptsKept
					check := func(done bool) {
						t.Helper()
						list := q.sent.snapshot()
						if len(list) != sentPromptsKept || promptNumber(list[0].ID) != uint64(n+2-sentPromptsKept) {
							t.Fatalf("wrong public history after %d prompts", n)
						}
						_, err := h.d.verbReadAgent(nil, mustJSON(map[string]string{"session": h.s.Name(), "answer_to": id}))
						if expired && (err == nil || err.Code != ErrVerbInvalidParams) || !expired && err != nil {
							t.Fatalf("public lookup: %v", err)
						}
						p, found := q.sent.get(id)
						if !done && (!found || !p.Pinned || p.Expired != expired || p.Position.After != "prior" || p.First != body) {
							t.Fatalf("missing evidence: %+v", p)
						}
						if done && (p.Pinned || found == expired || found && !p.Took || needsLegacyQueue(q.sent.handoff())) {
							t.Fatalf("retained private data: %+v", p)
						}
						if expired && len(q.sent.typedInto("pane")) != 0 {
							t.Fatal("expired prompt entered public matching")
						}
						notices, _, _ := h.d.attention.list(attentionQuery{kinds: map[string]bool{AttentionNotice: true}})
						t.Logf("newer=%d done=%t pinned=%t public=%d expired=%t queued=%d notices=%d writes=%d", n, done, p.Pinned, len(list), expired, q.count("pane"), len(notices), len(h.wire))
						if done && (len(notices) != 0 || q.count("pane") != 0) || !done && phase == "late" && len(notices) != 1 || len(h.wire) != 0 {
							t.Fatal("wrong queue, warning or replay")
						}
					}
					check(false)
					h.d.noteProtocolTurn("other", &prior, h.pid)
					h.requireIDs(id)
					h.feed("\r")
					h.accept(h.request("turn/start", body), "matching")
					h.finish("matching", "accepted")
					if phase == "draft" && nextCodexEvent(t, h.done) != PromptSent {
						t.Fatal("missing immediate confirmation")
					}
					time.Sleep(30 * time.Second)
					synctest.Wait()
					check(true)
					if err := matchCodexStarts(shutdownStarts(t, h), codexStart{0, 3, body, "matching"}); err != nil {
						t.Fatal(err)
					}
				})
			})
		}
	}
}

func TestCodexQueueLegacyExpiryRejectsUnrelatedTurns(t *testing.T) {
	for _, mode := range []string{"pane", "process", "conversation", "question", "ambiguous", "missing"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := legacyPane(t)
				const body = "same question"
				id := h.queueShell(body)
				h.feed(nextCodexEvent(t, h.wire))
				h.screen.until(t, "> "+body)
				paintPane(t, h.p, "> "+body)
				if nextCodexEvent(t, h.wire) != "\r" || nextCodexEvent(t, h.done) != PromptStalled {
					t.Fatal("missing stall")
				}
				h.fillPromptHistory(256)
				target, pid := "pane", h.pid
				record := agentproto.TurnRecord{Key: "unrelated", Conversation: "local", Question: body, Stop: agentproto.StopFinished}
				switch mode {
				case "pane":
					target = "other"
				case "process":
					pid++
				case "conversation":
					record.Conversation = "different"
				case "question":
					record.Question = "different"
				case "ambiguous":
					h.d.notePrompt(h.s, "pane", body)
				}
				if mode != "missing" {
					h.d.noteProtocolTurn(target, &record, pid)
				}
				h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventAgentState, Window: "pane", State: "working"})
				h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventAgentState, Window: "pane", State: "done"})
				time.Sleep(30 * time.Second)
				synctest.Wait()
				h.requireIDs(id)
				h.noStart()
				h.refuseCancel(id)
				if len(h.wire) != 0 || !needsLegacyQueue(h.d.queue.sent.handoff()) || len(h.d.queue.sent.snapshot()) != 256 {
					t.Fatal("retry or lost evidence")
				}
				h.d.queue.dropWindow("pane")
				if _, ok := h.d.queue.sent.get(id); ok {
					t.Fatal("pane removal leaked expired evidence")
				}
				if err := matchCodexStarts(shutdownStarts(t, h)); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

func TestCodexQueueLegacyExpiryImport(t *testing.T) {
	for _, mode := range []string{"text", "parts", "missing-parts", "saved"} {
		t.Run(mode, func(t *testing.T) {
			const id = "q1-old"
			e := handoffQueueEntry{ID: id, Text: []byte("one\r\ntwo"), Stalled: true, SubmissionUnknown: true}
			p := sentPrompt{ID: id, Window: "pane", Session: "s", Position: promptPosition{Protocol: true, PID: 73, Thread: "local", After: "prior"}, At: 1234, Pinned: true, Expired: true, Stalled: true}
			want := "one"
			switch mode {
			case "parts", "missing-parts":
				e.Parts = []handoffQueuePart{{Kind: queuePartText, Text: []byte("placeholder")}}
				if mode == "parts" {
					e.Typed = [][]byte{[]byte("typed "), []byte("value\nnext")}
					want = "typed value"
				} else {
					want = ""
				}
			case "saved":
				p.First = "original"
				want = p.First
			}
			data := handoffQueue{Seq: 257, Receipts: true, Sent: []sentPrompt{p}, Panes: []handoffQueuePane{{Window: "pane", SID: "s", Entries: []handoffQueueEntry{e}}}}
			for range 2 {
				var q agentQueues
				q.restore(data)
				got, ok := q.sent.get(id)
				if !ok || got.First != want || got.At != p.At || got.Position != p.Position || !got.Expired || !got.Pinned || len(q.sent.snapshot()) != 0 {
					t.Fatal(got)
				}
				if len(q.sent.typedFor("pane", "other")) != 0 || len(q.sent.typedFor("other", id)) != 0 || len(q.sent.typedInto("pane")) != 0 {
					t.Fatal("private match escaped its pane or ID")
				}
				data = q.handoffState()
			}
		})
	}
}
