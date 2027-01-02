package main

import (
	"testing"
)

func TestSearchThenAgents(t *testing.T) {
	a := newCommandTestApp(t, "Studio")
	a.ch.palette.ShowWith("Worker")
	a.openMode("agents")
	if a.ch.palette.Open.Peek() || !a.ag.Open.Peek() {
		t.Fatal("search covers the agent page")
	}
	a.ch.gotoP.ShowWith("Worker")
	a.openMode("")
	if a.ch.gotoP.Open.Peek() {
		t.Fatal("search covers the panes")
	}
}
