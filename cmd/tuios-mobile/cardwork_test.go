package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type talkRig struct {
	phone.Backend
	pages map[string]appui.Page
	reads chan string
	fail  error
}

func (r *talkRig) Transcript(_, _, _, after, before string) (appui.Page, error) {
	r.reads <- after + "<" + before
	return r.pages[after+"<"+before], r.fail
}

// TestTheCardReadsOnlyNews: the card reads the conversation once, back to the
// start of the turn, and again only after news and a pause.
func TestTheCardReadsOnlyNews(t *testing.T) {
	edit := func(n int) []appui.Entry {
		id := fmt.Sprint("t", n)
		return []appui.Entry{
			{ID: "c" + id, Role: transcriptview.RoleAssistant, Kind: transcriptview.KindToolCall, Tool: "Edit", ToolID: id, Diff: &transcriptview.Diff{File: "split.go", Added: 10, Removed: 2}},
			{ID: "r" + id, Role: transcriptview.RoleTool, Kind: transcriptview.KindToolResult, ToolID: id, Status: transcriptview.StatusOK},
		}
	}
	r := &talkRig{reads: make(chan string, 20), pages: map[string]appui.Page{
		"<":   {Entries: edit(2), Cursor: "c1", Older: "o1"},
		"<o1": {Entries: append([]appui.Entry{{ID: "p", Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Split it", At: 5000}}, edit(1)...)},
		"c1<": {Entries: edit(3), Cursor: "c2"},
	}}
	changed := make(chan struct{}, 20)
	w := newCardWork(r, func() { changed <- struct{}{} })
	w.gap = 30 * time.Millisecond
	ag := dc.Agent{Session: "web", Window: "w1", State: dc.AgentWorking}
	ms := []phone.Machine{{Name: "studio", State: appui.State{Up: true, Agents: []dc.Agent{ag}}}}
	key := phone.AgentKey{Machine: "studio", Session: "web", Window: "w1"}
	want := func(what string, c livecard.Changes) {
		t.Helper()
		<-changed
		got := w.of(ms, key)
		if !got.Known || got.Changes == nil || *got.Changes != c || got.Start != 5000 {
			t.Fatalf("%s: %+v, %+v", what, got, got.Changes)
		}
	}
	if w.of(ms, key).Known {
		t.Fatal("known before the first read")
	}
	want("the first read", livecard.Changes{Files: 1, Added: 20, Removed: 4})
	if len(r.reads) != 2 {
		t.Fatalf("%d reads", len(r.reads))
	}
	start := time.Now()
	ms[0].State.Agents[0].Meta = map[string]any{appui.MetaNow: "Edit: split.go"}
	w.of(ms, key)
	if len(r.reads) != 2 {
		t.Fatal("no pause between two reads")
	}
	<-changed
	w.of(ms, key)
	want("after news", livecard.Changes{Files: 1, Added: 30, Removed: 6})
	if d := time.Since(start); d < w.gap/2 {
		t.Fatalf("the second read came after %v", d)
	}
	var reads []string
	for len(r.reads) > 0 {
		reads = append(reads, <-r.reads)
	}
	if !slices.Equal(reads, []string{"<", "<o1", "c1<"}) {
		t.Fatalf("reads %q", reads)
	}
}

// TestTheCardWithoutTheRight: a machine that shows no conversation gives a card
// without a plan and words, and the app does not ask it.
func TestTheCardWithoutTheRight(t *testing.T) {
	r := &talkRig{reads: make(chan string, 1)}
	w := newCardWork(r, func() {})
	ms := []phone.Machine{{Name: "studio", Rights: phone.Rights{May: map[string]bool{"transcripts": false}}, State: appui.State{Up: true, Agents: []dc.Agent{{Session: "web", Window: "w1", State: dc.AgentWorking}}}}}
	if got := w.of(ms, phone.AgentKey{Machine: "studio", Session: "web", Window: "w1"}); !got.Known || len(r.reads) != 0 {
		t.Fatalf("%+v after %d reads", got, len(r.reads))
	}
}
