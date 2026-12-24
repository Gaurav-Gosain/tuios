package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var _ screen = (*phone.App)(nil)

func rightItem(id, machine string) dc.AttentionItem {
	return dc.AttentionItem{ID: id, Kind: dc.AttentionAsk, RequestID: "r" + id, Name: machine, Summary: "Let " + machine + " type in panes?", Options: []string{"Yes", "No"},
		Access: &dc.AccessAsk{Kind: "machine", Access: "write", Machine: machine}}
}

func rightPush(id, machine string) pushPayload {
	return pushPayload{V: 1, Type: "open", ID: id, Kind: dc.AttentionAsk, Name: machine, Summary: "Let " + machine + " type in panes?", RequestID: "r" + id, Options: []string{"Yes", "No"}}
}

const otherAsks = "2|phone asks|Let phone type in panes?|Yes|No"

const otherAsksThere = "2|phone asks|Let phone type in panes?\nAnswer this on studio."

// TestTheAskingDeviceIsQuiet: a device that asks for a right gets no
// notification about its own request, also when the list has it before the
// answer to the call. The request of another device shows.
func TestTheAskingDeviceIsQuiet(t *testing.T) {
	r := alerts(t)
	r.on = map[string]bool{"1": false, "2": false}
	done := r.n.ask("studio")
	r.items(rightItem("1", "tablet"), rightItem("2", "phone"))
	r.want("before the answer to the call")
	done("r1")
	r.want("the request of the other device", otherAsksThere)
	r.n.setFront(false)
	r.n.sync()
	r.want("in the background", otherAsksThere)
	r.start()
	r.n.seen = true
	r.n.sync()
	r.want("after a new start", otherAsksThere)
	r.items(rightItem("2", "phone"))
	if len(r.n.kept.Own) != 0 {
		t.Fatalf("a closed request stays: %+v", r.n.kept.Own)
	}
}

// TestThePushOfTheOwnRequest: a push about the own request shows nothing, also
// when it comes before the answer to the call. A call that fails gives the
// push back.
func TestThePushOfTheOwnRequest(t *testing.T) {
	r := alerts(t)
	r.n.setFront(false)
	r.link(false)
	done := r.n.ask("studio")
	r.n.fromPush("studio", rightPush("1", "tablet"))
	r.n.fromPush("studio", rightPush("2", "phone"))
	r.want("before the answer to the call")
	done("r1")
	r.want("the request of the other device", otherAsks)
	r.n.fromPush("studio", rightPush("1", "tablet"))
	r.want("the push comes again", otherAsks)
	r.n.fromPush("studio", pushPayload{V: 1, Type: "close", ID: "2"})
	r.want("answered from another place")
	done = r.n.ask("studio")
	r.n.fromPush("studio", rightPush("2", "phone"))
	done("")
	r.want("the call failed", otherAsks)
}

// TestTheCountLeavesOutTheOwnRequest: the count only mode does not count the
// request of this device.
func TestTheCountLeavesOutTheOwnRequest(t *testing.T) {
	r := alerts(t)
	r.on = map[string]bool{"1": false}
	r.n.ask("studio")("r1")
	r.items(rightItem("1", "tablet"))
	r.n.setFront(false)
	r.link(false)
	r.n.fromPush("studio", pushPayload{V: 1, Type: "open", ID: "1", ContentFree: true, Count: 1})
	r.want("only the own request")
	r.n.fromPush("studio", pushPayload{V: 1, Type: "open", ID: "3", ContentFree: true, Count: 2})
	r.want("one more", "waiting|Agents need you on studio|1 request waits. Open tuios to answer.")
	r.n.fromPush("studio", pushPayload{V: 1, Type: "close", ID: "1", ContentFree: true, Count: 1})
	r.want("the own request closed", "waiting|Agents need you on studio|1 request waits. Open tuios to answer.")
}

// TestAPushForThePaneOnTheScreen: the link is lost while the person looks at
// the pane. A push about that pane shows nothing until the app goes away, and
// then it makes no sound.
func TestAPushForThePaneOnTheScreen(t *testing.T) {
	r := alerts(t)
	r.looks = "w1"
	r.link(false)
	r.n.fromPush("studio", push("1", ""))
	r.want("the pane is on the screen")
	r.n.setFront(false)
	r.want("the app went away", "1|a1: Run this command?|rm -rf build|Allow once"+reject)
	if r.loud != 0 {
		t.Fatal("a request the person saw makes a sound")
	}
	r.n.fromPush("studio", push("2", ""))
	if r.loud != 1 {
		t.Fatalf("%d sounds for the request of another pane", r.loud)
	}
}
