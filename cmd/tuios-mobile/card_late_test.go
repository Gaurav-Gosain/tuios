package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type lateCard struct {
	phone.Backend
	began, release chan struct{}
}

func (b lateCard) Transcript(_, _, _, _, _ string) (appui.Page, error) {
	close(b.began)
	<-b.release
	return appui.Page{Cursor: "1", Entries: []appui.Entry{{ID: "a", Role: "assistant", Kind: "text", Text: "Old update."}}}, nil
}
func TestCardDiscardsLateUpdateAfterReadAccessEnds(t *testing.T) {
	b := lateCard{began: make(chan struct{}), release: make(chan struct{})}
	changed := make(chan struct{}, 1)
	w := newCardWork(b, func() { changed <- struct{}{} })
	key := phone.AgentKey{Machine: "studio", Session: "web", Window: "w1"}
	ms := []phone.Machine{{Name: "studio", State: appui.State{Up: true, Agents: []dc.Agent{{Session: "web", Window: "w1", State: dc.AgentWorking}}}}}
	w.of(ms, key)
	<-b.began
	ms[0].Rights = phone.Rights{May: map[string]bool{"transcripts": false}}
	w.of(ms, key)
	close(b.release)
	<-changed
	ms[0].State.Up = false
	if got := w.of(ms, key); got.Say != "" {
		t.Fatalf("The offline card restored %q after access ended.", got.Say)
	}
}
