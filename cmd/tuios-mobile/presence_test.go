package main

import (
	"slices"
	"testing"
	"time"
)

// TestAWakeIsNoReturn: the Lock Screen wakes and the app is active for a moment.
// The app stays away, with its background time. A real return counts after a
// second, and at once after a long time away.
func TestAWakeIsNoReturn(t *testing.T) {
	r := &cardRig{t: t, clock: time.Unix(1e9, 0)}
	var told []bool
	r.launch()
	r.p.tell = func(away bool) { told = append(told, away) }
	is := func(what string, awake int, want ...bool) {
		t.Helper()
		if !slices.Equal(told, want) || r.awake != awake {
			t.Fatalf("%s: told %v and awake %d, want %v and %d", what, told, r.awake, want, awake)
		}
	}
	r.held = true
	r.p.leaves()
	r.p.leaves()
	is("the app leaves", 1, true)
	r.wait(3 * time.Second)
	r.do("wake")
	r.wait(5 * time.Second)
	is("the Lock Screen wakes", 1, true)
	r.p.comes()
	r.wait(2 * time.Second)
	is("the person is back", 0, true, false)
	r.p.leaves()
	r.wait(25 * time.Second)
	r.do("wake")
	is("a wake after a long time", 1, true, false, true, false, true)
	r.held = false
	r.wait(15 * time.Second)
	is("nothing holds the link", 0, true, false, true, false, true)
}
