package app

import "testing"

func TestWaitAnyAgentRow(t *testing.T) {
	e := sidebarAgentEntry{State: "idle", WaitsOn: "for mail"}
	if got := agentRowStateWords(e); got != "waits for mail" {
		t.Fatal(got)
	}
	if got := e.waitDetail(); got != "Waits for mail" {
		t.Fatal(got)
	}
}
