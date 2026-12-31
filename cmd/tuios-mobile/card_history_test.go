package main

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestCardReopensAtTheLatestPage(t *testing.T) {
	const n = 5 * appui.TranscriptPage
	b := &talkRig{reads: make(chan string, 20), pages: map[string]appui.Page{}}
	latest := appui.Page{Cursor: "new", Entries: []appui.Entry{{ID: "prompt", Kind: "text", Role: "user", Text: "What changed?"}, {ID: "answer", Kind: "text", Role: "assistant", Text: "The final answer."}}}
	b.pages["<"] = latest
	var c appui.Conversation
	older := appui.Page{Cursor: "0"}
	for i := range n {
		older.Entries = append(older.Entries, appui.Entry{ID: fmt.Sprint(i), Kind: "text", Role: "user", Text: "Earlier prompt"})
	}
	c.Take(older)
	for i := range 8 {
		b.pages[fmt.Sprint(i, "<")] = appui.Page{Cursor: fmt.Sprint(i + 1), More: true, Entries: []appui.Entry{{ID: fmt.Sprint(i + n), Kind: "text", Role: "assistant", Text: "Old answer."}}}
	}
	b.pages["8<"] = latest
	if err := newCardWork(b, func() {}).pages(phone.AgentKey{}, &c, true); err != nil {
		t.Fatal(err)
	}
	if got := phone.WorkOf(&c, true); got.Say != "The final answer." || len(c.Entries) > n {
		t.Fatalf("The card retained %d entries and shows %q.", len(c.Entries), got.Say)
	}
}
func TestCardSkipsAnEmptyPageOfHistory(t *testing.T) {
	b := &talkRig{reads: make(chan string, 20), pages: map[string]appui.Page{
		"1<": {Cursor: "2", More: true},
		"2<": {Cursor: "3", Entries: []appui.Entry{{ID: "2", Role: "assistant", Kind: "text", Text: "Next reply."}}},
	}}
	var c appui.Conversation
	c.Take(appui.Page{Cursor: "1", Entries: []appui.Entry{{ID: "1", Role: "user", Kind: "text", Text: "How?"}}})
	if err := newCardWork(b, func() {}).pages(phone.AgentKey{}, &c, true); err != nil {
		t.Fatal(err)
	}
	if c.Cursor() != "3" {
		t.Fatalf("The card stopped at %q.", c.Cursor())
	}
}
