package main

import (
	"slices"
	"testing"
)

// TestTheTouchThatStartsTheApp: a touch on a message or a link starts the app.
// It comes before the app has its screens, and waits for them.
func TestTheTouchThatStartsTheApp(t *testing.T) {
	var got []string
	var e early[string]
	e.take("the message that started the app")
	e.ready(func(s string) { got = append(got, s) })
	e.take("the next one")
	if want := []string{"the message that started the app", "the next one"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
