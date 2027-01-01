package session

import (
	"slices"
	"strings"
	"testing"
)

// TestSteadyTitlesLeaveOutSpinnerFrames: a subscriber with steady_titles hears
// each title once, and any other subscriber hears every frame as before.
func TestSteadyTitlesLeaveOutSpinnerFrames(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, _ := twoWindowSession(t, d, "work")
	every, steady := dialVerb(t, sp), dialVerb(t, sp)
	if hello := result(t, callP(steady, t, "hello", map[string]any{"client": "test", "protocol": 1})); hello["steady_titles"] != true {
		t.Fatalf("hello does not tell of steady_titles: %v", hello)
	}
	result(t, callP(every, t, "subscribe", map[string]any{"types": []string{EventWindowRetitled}}))
	result(t, callP(steady, t, "subscribe", map[string]any{"types": []string{EventWindowRetitled}, "steady_titles": true}))

	titles := []string{"⠂ Task one", "⠐ Task one", "⠂ Task one", "✳ Task one", "✳ Task one", "⠐ Task two", "⠂ Task two", "Task end"}
	script := ""
	for _, title := range titles {
		script += "printf '\\033]2;%s\\007' '" + title + "'; "
	}
	result(t, callP(dialVerb(t, sp), t, "send-text", map[string]any{"session": "work", "window": a, "text": script + "\n"}))

	heard := func(c *verbConn) []string {
		var got []string
		for {
			title, _ := readEvent(t, c)["title"].(string)
			if title == "Task end" {
				return append(got, title)
			}
			if strings.Contains(title, " Task ") && !strings.Contains(title, "printf") {
				got = append(got, title)
			}
		}
	}
	if got := heard(every); !slices.Equal(got, titles) {
		t.Errorf("a plain subscriber heard %q", got)
	}
	if got, want := heard(steady), []string{"⠂ Task one", "✳ Task one", "⠐ Task two", "Task end"}; !slices.Equal(got, want) {
		t.Errorf("a subscriber with steady_titles heard %q, want %q", got, want)
	}
}
