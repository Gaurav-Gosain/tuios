package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestSearchThenAgents(t *testing.T) {
	a := newApp(appOptions{Prefs: testPrefs(), Config: config.DefaultConfig(), LocalName: "Studio", Quit: func() {}})
	defer a.Detach()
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
