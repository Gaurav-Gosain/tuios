package session

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestCrewWatchRename(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, a, b := twoWindowSession(t, d, "crew")
	c := dialVerb(t, sp)
	setAgentState(t, c, "crew", a, "working", "", "")
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: b, To: a, Text: "before"})
	result(t, callP(c, t, "crew-map", map[string]any{"session": "crew", "watch": true}))
	if _, err := d.manager.RenameSession("crew", "team"); err != nil {
		t.Fatal(err)
	}
	s.crew.add("read", a, b, "")
	got := readStreamEvent(t, c)
	agents, events := got["agents"].([]any), got["events"].([]any)
	if len(agents) != 1 || agents[0].(map[string]any)["session"] != "team" ||
		len(events) != 1 || events[0].(map[string]any)["kind"] != "read" || events[0].(map[string]any)["session"] != "team" {
		t.Fatal(got)
	}
}

func TestCrewWatchLosesMail(t *testing.T) {
	d, sp := startTestDaemon(t)
	s, a, b := twoWindowSession(t, d, "crew")
	for range crewLimit {
		s.crew.add("read", a, b, "")
	}
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: b, To: a, Text: "before"})
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: a, To: b, Text: "second"})
	d.SetLinkPolicies(map[string]config.HostConfig{"*": {Allow: []string{"list", "mail"}}})
	c := dialVerb(t, LinkHumanSocketPath(sp))
	first := result(t, callP(c, t, "crew-map", map[string]any{"session": "crew", "watch": true}))
	if len(first["events"].([]any)) != crewLimit {
		t.Fatal(first)
	}
	d.SetLinkPolicies(map[string]config.HostConfig{"*": {Allow: []string{"list"}}})
	d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: b, To: a, Text: "after"})
	setAgentState(t, dialVerb(t, sp), "crew", a, "working", "", "")
	got := readStreamEvent(t, c)
	events := got["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["kind"] != "started" {
		t.Fatal(events)
	}
}

func TestCrewWatchSeparateHistories(t *testing.T) {
	d, _ := startTestDaemon(t)
	first := makeSessionWithWindow(t, d, "first")
	for i := range crewLimit {
		first.crew.push(CrewEvent{At: int64(i + 2), Kind: "read", From: "lead", To: "worker"})
	}
	w := crewWatch{last: d.crewSnapshot(nil, nil)}
	second := makeSessionWithWindow(t, d, "second")
	for _, at := range []int64{1, 2} {
		second.crew.push(CrewEvent{At: at, Kind: "read", From: "lead", To: "worker"})
	}
	events := w.changes(d.crewSnapshot(nil, nil)).Events
	if len(events) != 2 || events[0].Session != "second" || events[1].Session != "second" {
		t.Fatal(events)
	}
}
