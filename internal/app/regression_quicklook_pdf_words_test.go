package app

import (
	"encoding/json"
	"testing"
	"time"
)

func TestQuickLookPDFWordsFollowTheSelectedPage(t *testing.T) {
	m := &OS{Width: 120, Height: 40}
	target := quickLookTarget{name: "book.pdf", path: "/book.pdf", host: "build"}
	q := &m.quickLook
	q.open, q.target, q.pageWant = true, target, 1
	q.res = &quickLookResult{target: target, kind: "pdf", pages: 2, page: 1}
	m.transfers.call = func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "file-preview" || params["details"] != true {
			t.Fatalf("Unexpected request for PDF text. Got %s %v.", verb, params)
		}
		if params["page"] == 1 {
			return json.Marshal(map[string]any{"details": true, "words": "first"})
		}
		if params["page"] != 2 {
			t.Fatal("The request has no page number.")
		}
		return json.Marshal(map[string]any{"details": true, "words": "second"})
	}
	first := m.QuickLookNextView()().(quickLookDetailsMsg)
	m.applyQuickLookDetails(first)
	if q.view != quickLookViewWords || q.details.words[0] != "first" {
		t.Fatal("Quick Look did not show the first page.")
	}
	m.QuickLookNextView()
	m.QuickLookNextView()
	m.QuickLookLine(true)
	m.applyQuickLookPage(quickLookPageMsg{target: target, page: 2, res: &quickLookResult{target: target, kind: "pdf", page: 2, pages: 2}})
	if q.details != nil {
		t.Fatal("Quick Look kept the words of the first page.")
	}
	m.applyQuickLookDetails(first)
	if q.quickLookOffMain() || q.details != nil {
		t.Fatal("A late reply changed the selected page.")
	}
	m.applyQuickLookDetails(m.QuickLookNextView()().(quickLookDetailsMsg))
	if q.view != quickLookViewWords || q.details.words[0] != "second" {
		t.Fatal("Quick Look did not request the words of the second page.")
	}
	m.quickLookGoToLine(1)
	if q.quickLookOffMain() || q.details != nil {
		t.Fatal("Go to left the words of the second page on screen.")
	}
}
