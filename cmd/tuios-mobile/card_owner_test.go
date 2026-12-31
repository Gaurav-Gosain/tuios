package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestCardDropsThePreviousConversation(t *testing.T) {
	b := &talkRig{reads: make(chan string, 8), pages: map[string]appui.Page{
		"<": {Cursor: "1", Entries: []appui.Entry{{ID: "one", Role: "assistant", Kind: "text", Text: "The first conversation."}}},
	}}
	changed := make(chan struct{}, 8)
	w := newCardWork(b, func() { changed <- struct{}{} })
	w.gap = 0
	ag := dc.Agent{Session: "web", Window: "w1", State: dc.AgentWorking, AgentSessionID: "one"}
	ms := []phone.Machine{{Name: "studio", State: appui.State{Up: true, Agents: []dc.Agent{ag}}}}
	key := phone.AgentKey{Machine: "studio", Session: "web", Window: "w1"}
	w.of(ms, key)
	<-changed
	if got := w.of(ms, key); got.Say != "The first conversation." {
		t.Fatalf("First read gave %q.", got.Say)
	}
	ms[0].State.Agents[0].AgentSessionID = "two"
	b.pages["<"] = appui.Page{Cursor: "2", Entries: []appui.Entry{{ID: "two", Role: "assistant", Kind: "text", Text: "The second conversation."}}}
	if got := w.of(ms, key); got.Say != "" {
		t.Fatalf("The new agent shows %q.", got.Say)
	}
	<-changed
	if got := w.of(ms, key); got.Say != "The second conversation." {
		t.Fatalf("Second read gave %q.", got.Say)
	}
}
