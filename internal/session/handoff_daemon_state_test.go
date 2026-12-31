package session

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestHandoffRebuildsSharedEventJSON(t *testing.T) {
	old := newEventHubSize(4)
	first := old.subscribe(eventFilter{}, 1)
	defer old.unsubscribe(first)
	second := old.subscribe(eventFilter{}, 1)
	defer old.unsubscribe(second)
	old.publish(streamEvent{Type: EventAgentState, Window: "worker", State: "idle"})
	if len(first.ch) != 1 || len(second.ch) != 1 {
		t.Fatal("Both subscribers must receive the event.")
	}
	want := (<-first.ch).encoded
	if len(want) == 0 || !bytes.Equal(want, (<-second.ch).encoded) {
		t.Fatal("The subscribers did not receive the same encoded event.")
	}
	saved := old.handoffState()
	if len(saved.Ring) != 1 || len(saved.Ring[0].encoded) != 0 {
		t.Fatal("The ring must keep one event without the cached JSON.")
	}
	var events handoffEvents
	roundTripJSON(t, saved, &events)
	next := newEventHubSize(4)
	next.restore(events)
	got, err := appendEventLine(nil, next.ring[0])
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("Restored event = %q, want %q. Error = %v", got, want, err)
	}
}

// TestHandoffKeepsRelayedEventsAndNotices puts a hub and a bus through the
// JSON the manifest writes, and checks what JSON alone would lose.
func TestHandoffKeepsRelayedEventsAndNotices(t *testing.T) {
	old := newEventHubSize(4)
	old.retain(&streamEvent{Seq: 5, Type: EventAgentState, relayed: true})
	old.retain(&streamEvent{Seq: 6, Type: EventAgentState})
	old.Seq, old.LastTMLSeq = 6, 4

	var events handoffEvents
	roundTripJSON(t, old.handoffState(), &events)
	hub := newEventHubSize(4)
	hub.restore(events)
	if hub.LastTMLSeq != 4 {
		t.Errorf("lastTMLSeq = %d after the handoff, want 4", hub.LastTMLSeq)
	}
	if !hub.ring[0].relayed || hub.ring[1].relayed {
		t.Errorf("relayed = %v, %v after the handoff, want true, false", hub.ring[0].relayed, hub.ring[1].relayed)
	}

	until := time.Now().Add(time.Minute).Round(0).UTC()
	bus := newAgentBus()
	bus.leaseSeq = 3
	bus.noticed = map[string]noticeMark{
		"pane-a": {id: 9, sid: "s"},
		"pane-b": {id: 2, sid: "s", lease: 3, leaseTo: 4, leaseUntil: until},
	}
	var mail handoffMail
	roundTripJSON(t, bus.handoffState(), &mail)
	next := newAgentBus()
	next.restore(mail, nil)
	if !reflect.DeepEqual(next.noticed, bus.noticed) || next.leaseSeq != 3 {
		t.Errorf("notices after the handoff = %+v (lease seq %d), want %+v (3)", next.noticed, next.leaseSeq, bus.noticed)
	}
	if !next.commitNotice("pane-b", 3) {
		t.Error("a hook's lease from the old image does not commit on the new one")
	}
}

func roundTripJSON(t *testing.T, in, out any) {
	t.Helper()
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
}

func TestEvictedReplyKeepsItsThreadAcrossHandoffAndLogRenewal(t *testing.T) {
	b := busWith("s")
	root := mustMail(t, b, "s", AgentMessage{Kind: agentMsgDirect, To: "lead", Text: "question"})
	reply := mustMail(t, b, "s", AgentMessage{Kind: agentMsgDirect, To: "worker", ReplyTo: root.ID, Text: "answer"})
	for range agentMailboxMaxMessages {
		mustMail(t, b, "s", AgentMessage{Kind: agentMsgDirect, To: "lead", Text: "next"})
	}
	if held(b, "s", reply.ID) || b.resolveThread("s", reply.ID) != root.ID {
		t.Fatal("The test needs an evicted reply with a known thread")
	}
	var saved handoffMail
	roundTripJSON(t, b.handoffState(), &saved)
	next := newAgentBus()
	next.restore(saved, nil)
	log := newSavedMessages()
	rows, _ := mailRows(&saved, nil, time.Now())
	for _, row := range rows {
		log.apply(decodeLogRow(encodeLogRow(nil, row)))
	}
	for _, bus := range []*agentBus{next, log.bus} {
		if got := bus.resolveThread("s", reply.ID); got != root.ID {
			t.Errorf("Reply %d resolves to thread %d, want %d", reply.ID, got, root.ID)
		}
		late := mustMail(t, bus, "s", AgentMessage{Kind: agentMsgDirect, To: "lead", ReplyTo: reply.ID, Text: "follow up"})
		if !late.ReplyToMissing || late.ThreadID != root.ID {
			t.Errorf("The follow-up has thread %d, want %d and a missing parent", late.ThreadID, root.ID)
		}
	}
}
