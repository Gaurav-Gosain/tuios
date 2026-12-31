package session

import "testing"

func TestTMLStreamStartsBeforeAnnouncingThePane(t *testing.T) {
	d, socket := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	announcements := d.events.subscribe(eventFilter{types: map[string]bool{EventTMLSurface: true}}, 1)
	defer d.events.unsubscribe(announcements)
	c := dialVerb(t, socket)
	opened := result(t, callP(c, t, "tml-open", map[string]any{
		"session": "work", "doc": "<col><text>Ready</text></col>", "target": "pane", "events": true,
	}))
	surface, ok := opened["surface"].(string)
	if !ok || surface == "" {
		t.Fatalf("No surface in %v.", opened)
	}
	select {
	case first := <-announcements.ch:
		seq, ok := opened["seq"].(float64)
		if first.TMLSurface == nil || first.TMLSurface.Surface != surface || !ok || uint64(seq) >= first.Seq {
			t.Errorf("The stream started at %v. The pane appeared at %d.", opened["seq"], first.Seq)
		}
	default:
		t.Fatal("The daemon did not announce the pane.")
	}
	if err := d.tmlClose(surface, "save", true, TMLClosedByPerson); err != nil {
		t.Fatal(err)
	}
	event := c.readResp(t)
	body, _ := event["tml"].(map[string]any)
	if body["surface"] != surface || body["reason"] != TMLClosedByPerson || body["value"] != "save" {
		t.Fatalf("The stream lost the answer. Got %v.", event)
	}
}
