package session

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/charmbracelet/x/ansi"
)

func TestCodexQueueBusyPair(t *testing.T) {
	for _, mode := range []string{"working", "stale-idle", "stale-done", "older-adapter"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newCodexQueueTest(t)
				h.d.queue.rest = 0
				h.d.promptStallOverride = 0
				h.connect()
				peer := historyPane(h, 1)
				const first = "first request"
				const second = "second request"
				head, tail := h.enqueue(first), h.enqueue(second)
				req, ticket := h.start(head, first)
				h.accept(req, "one")
				if status := nextCodexEvent(t, h.done); status != PromptSent {
					t.Fatal(status)
				}
				synctest.Wait()
				h.requireIDs(tail)
				for len(h.screen) > 0 {
					<-h.screen
				}
				report := func(state string) {
					if err := h.Report(t.Context(), state, "", "", ""); err != nil {
						t.Fatal(err)
					}
					h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventAgentState, Window: "pane", State: state})
				}
				if mode == "older-adapter" {
					rp := h.p.pty.(*remotePane)
					rp.mu.Lock()
					rp.fg.argv = []string{"tuios", "agent-proto", "--protocol", "codex", "--", "codex", "--queue-tickets"}
					rp.mu.Unlock()
				}
				if mode != "working" {
					time.Sleep(time.Second)
					if mode == "stale-done" {
						report("done")
					} else {
						report("idle")
					}
				}
				time.Sleep(2 * time.Second)
				synctest.Wait()
				stale := strings.HasPrefix(mode, "stale-")
				if stale {
					frame := nextCodexEvent(t, h.wire)
					if !strings.HasPrefix(frame, "\x1b[>200~queue/") || !strings.HasSuffix(frame, "\n"+second+bracketedPasteEnd) {
						t.Fatalf("ordinary input sent while busy: %q", frame)
					}
					h.feed(frame[:len(frame)-1])
					h.feed(frame[len(frame)-1:])
					synctest.Wait()
					p, _ := h.d.queue.sent.get(tail)
					if !p.Position.Staged || p.Position.Ticket == "" || p.Position.Ticket == ticket {
						t.Fatal("missing distinct staged ticket")
					}
					bogus := &agentproto.TurnRecord{Key: p.Position.Ticket, Conversation: "local", QueueDraft: "queue"}
					h.d.queue.protocolReceipt(peer.p.windowID, bogus, peer.pid)
					h.d.queue.protocolReceipt("pane", bogus, peer.pid)
					h.d.queue.protocolReceipt("pane", &agentproto.TurnRecord{Key: ticket, Conversation: "local", QueueDraft: "queue"}, h.pid)
					h.d.queue.protocolReceipt("pane", &agentproto.TurnRecord{Key: p.Position.Ticket, Conversation: "other", QueueDraft: "queue"}, h.pid)
					time.Sleep(6 * time.Second)
					synctest.Wait()
					if status := nextCodexEvent(t, h.done); status != PromptStalled {
						t.Fatal(status)
					}
					report("working")
				}
				check := func(phase string) {
					t.Helper()
					synctest.Wait()
					for len(h.screen) > 0 {
						f := <-h.screen
						if strings.Contains(ansi.Strip(f), second) {
							t.Fatalf("%s: follower reached editor", phase)
						}
						feedVT(t, h.p, f)
					}
					a := h.d.promptAnswer(h.s, tail, "")
					state, why := h.d.queue.entryOf("pane", tail)
					t.Logf("%s state=%s reason=%q taken=%t pending=%d peer writes=%d draft=%t", phase, state, why, a.Prompt.Taken, h.d.queue.count("pane"), len(peer.wire), protocolBox(h.p).Draft)
					if a.Prompt.Taken || len(a.Turns) != 0 || a.Open != nil || len(h.wire) != 0 || len(peer.wire) != 0 || protocolBox(h.p).Draft || !stale && a.Prompt.SentAt != 0 {
						t.Fatalf("%s: follower started, was typed or went to peer", phase)
					}
					h.requireIDs(tail)
					h.noStart()
					peer.noStart()
				}
				time.Sleep(186 * time.Second)
				check("prior still active")
				if mode == "older-adapter" {
					h.d.queue.shut(time.Second)
				}
				h.finish("one", "first answer")
				synctest.Wait()
				got := h.d.promptAnswer(h.s, head, "")
				if len(got.Turns) != 1 || got.Turns[0].Answer != "first answer" {
					t.Fatal("lost first answer")
				}
				want := []codexStart{{1, 3, first, "one"}}
				if mode == "working" {
					h.d.noteQueueEvent(h.s.Name(), SessionEvent{Type: EventAgentState, Window: "pane", State: "done"})
					secondReq, secondTicket := h.start(tail, second)
					if secondTicket == ticket {
						t.Fatal("same ticket")
					}
					h.accept(secondReq, "two")
					if status := nextCodexEvent(t, h.done); status != PromptSent {
						t.Fatal(status)
					}
					h.finish("two", "second answer")
					end := h.d.promptAnswer(h.s, tail, "")
					if len(end.Turns) != 1 || end.Turns[0].Answer != "second answer" {
						t.Fatal("wrong second answer")
					}
					want = append(want, codexStart{1, 4, second, "two"})
					h.requireIDs()
				} else {
					check("prior finished")
					h.feed("\r")
					time.Sleep(150 * time.Second)
					check("after bare Enter")
				}
				if err := matchCodexStarts(shutdownStarts(t, peer, h), want...); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}
