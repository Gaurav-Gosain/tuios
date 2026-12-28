package session

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

type codexStart struct {
	server, id int
	body, turn string
}

func shutdownStarts(t *testing.T, servers ...*codexQueueTest) []codexStart {
	t.Helper()
	for _, h := range servers {
		h.shutdown()
	}
	var starts []codexStart
	for i, h := range servers {
		before := len(starts)
		handshake := []string{"initialize", "initialized", "thread/start"}
		for n, raw := range h.trace {
			t.Logf("server=%d pid=%d rpc=%d %s", i, h.pid, n+1, raw)
			var call struct {
				Method string
				ID     int
				Params struct {
					ThreadID string
					Input    []struct{ Type, Text string }
				}
			}
			if err := json.Unmarshal([]byte(raw), &call); err != nil {
				t.Fatal(err)
			}
			if n < len(handshake) && call.Method != handshake[n] {
				t.Fatalf("bad initialization on server %d: %s", i, raw)
			}
			if call.Method != "turn/start" {
				continue
			}
			input := call.Params.Input
			if call.Params.ThreadID != "local" || len(input) != 1 || input[0].Type != "text" {
				t.Fatalf("wrong input on server %d: %s", i, raw)
			}
			starts = append(starts, codexStart{i, call.ID, input[0].Text, h.accepted[call.ID]})
		}
		if len(h.trace) < len(handshake) {
			t.Fatalf("incomplete initialization on server %d", i)
		}
		t.Logf("EOF server=%d pid=%d messages=%d starts=%d replies=%v", i, h.pid, len(h.trace), len(starts)-before, h.accepted)
	}
	return starts
}

func matchCodexStarts(got []codexStart, want ...codexStart) error {
	if !slices.Equal(got, want) {
		return fmt.Errorf("through shutdown got %d starts %#v, want %d %#v", len(got), got, len(want), want)
	}
	return nil
}

func TestCodexQueueDuplicateControl(t *testing.T) {
	if err := codexDuplicateDelivery(t); err == nil {
		t.Fatal("the request counter accepted an intentional duplicate")
	} else {
		t.Logf("rejected intentional duplicate: %v", err)
	}
}

func codexDuplicateDelivery(t *testing.T) error {
	t.Helper()
	const body = "duplicate\n  界"
	h := newCodexQueueTest(t)
	h.connect()
	id := h.enqueue(body)
	stage := nextCodexEvent(t, h.wire)
	h.feed(stage)
	submit := nextCodexEvent(t, h.wire)
	p, _ := h.d.queue.sent.get(id)
	if p.Position.Ticket == "" || submit != string(agentproto.QueueSubmit(p.Position.Ticket, false)) {
		t.Fatal("wrong submit")
	}
	h.feed(submit)
	h.accept(h.request("turn/start", body), "same-id")
	if status := nextCodexEvent(t, h.done); status != PromptSent {
		t.Fatal(status)
	}
	h.finish("same-id", "one")
	next := h.restore()
	next.connect()
	next.noStart()
	next.feed(stage)
	if a := nextCodexEvent(t, next.records); a.Turn == nil || a.Turn.Key != p.Position.Ticket || a.Turn.QueueDraft != "queue" {
		t.Fatal("wrong duplicate ticket")
	}
	next.feed(submit)
	next.accept(next.request("turn/start", body), "same-id")
	next.finish("same-id", "two")
	h.noStart()
	next.noStart()
	got := shutdownStarts(t, h, next)
	if !slices.Equal(got, []codexStart{{0, 3, body, "same-id"}, {1, 3, body, "same-id"}}) {
		t.Fatalf("did not observe both injected starts: %+v", got)
	}
	t.Logf("replayed id=%s ticket=%s on fresh server", id, p.Position.Ticket)
	return matchCodexStarts(got, codexStart{0, 3, body, "same-id"})
}
