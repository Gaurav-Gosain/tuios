package editor

import (
	"strings"
	"testing"
)

func TestRenameAppFromTitle(t *testing.T) {
	var name string
	src := idea2(t, "empty")
	e, h := host(t, Options{Source: src, Save: func(title string, _ []byte) error { name = title; return nil }}, 92, 26)
	click(t, h, "My app")
	h.Type("Match score")
	h.Press("esc")
	if name != "" || string(src) != string(e.Source()) {
		t.Fatal("Escape changed the app")
	}
	click(t, h, "My app")
	h.Type("North & South")
	h.Press("enter")
	valid(t, e.Source())
	if name != "North & South" || !strings.Contains(string(e.Source()), `title="North &amp; South"`) {
		t.Fatal(h.Text())
	}
	h.Press("ctrl+z")
	if name != "My app" || string(src) != string(e.Source()) {
		t.Fatal("undo did not restore the app")
	}
}

func TestTitleStaysOutOfThePage(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "shop")}, 80, 24)
	click(t, h, "Cups today")
	click(t, h, "My coffee")
	h.Type("Coffee for two")
	h.Press("enter")
	has(t, h, "Cups today", "Good morning, Mia")
	if e.title() != "Coffee for two" {
		t.Fatal(h.Text())
	}
	h.Press("ctrl+z")
	click(t, h, "My coffee")
	h.Press("backspace", "enter")
	has(t, h, "Type a name")
	h.Press("esc")
	if e.title() != "My coffee shop" {
		t.Fatal(h.Text())
	}
}
