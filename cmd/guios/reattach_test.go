package main

import "testing"

func TestAttachWaitsForCurrentHostState(t *testing.T) {
	h := &host{conn: connReady}
	a := &App{hosts: []*host{h}, terms: map[string]*termEntry{}}
	a.ensureTerm("saved")
	if a.terms["saved"] != nil {
		t.Fatal("started an attach before the new client received the saved pane")
	}
}
