package session

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestHandoffCarriesEveryEventCounter fails when the event hub gains a
// last*Seq counter, or streamEvent an unexported field, that the handoff does
// not carry. A counter left behind comes back as 0 after a live upgrade, and a
// subscriber that resumes across it gets no gap marker for what it missed.
func TestHandoffCarriesEveryEventCounter(t *testing.T) {
	hub := reflect.TypeOf(eventHub{})
	carried := reflect.TypeOf(handoffEvents{})
	for i := range hub.NumField() {
		name := hub.Field(i).Name
		if !strings.HasPrefix(name, "last") || !strings.HasSuffix(name, "Seq") {
			continue
		}
		want := "L" + name[1:]
		if _, ok := carried.FieldByName(want); !ok {
			t.Errorf("eventHub.%s has no handoffEvents.%s, so a live upgrade resets it to 0", name, want)
		}
	}
	ev := reflect.TypeOf(streamEvent{})
	for i := range ev.NumField() {
		if f := ev.Field(i); !f.IsExported() && f.Name != "relayed" && f.Name != "encoded" {
			t.Errorf("streamEvent.%s is unexported, so the ring's JSON drops it in a live upgrade; carry it in handoffEvents", f.Name)
		}
	}
}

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
	old.retain(streamEvent{Seq: 5, Type: EventAgentState, relayed: true})
	old.retain(streamEvent{Seq: 6, Type: EventAgentState})
	old.seq, old.lastTMLSeq = 6, 4

	var events handoffEvents
	roundTripJSON(t, old.handoffState(), &events)
	hub := newEventHubSize(4)
	hub.restore(events)
	if hub.lastTMLSeq != 4 {
		t.Errorf("lastTMLSeq = %d after the handoff, want 4", hub.lastTMLSeq)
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
