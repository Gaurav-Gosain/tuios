package editor

import (
	"strings"
	"testing"
)

func TestSmallIdeasKeepTheirNames(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {48, 13}, {70, 15}, {80, 12}} {
		e, h := host(t, Options{}, size[0], size[1])
		h.Draw()
		for _, it := range ideas {
			has(t, h, it.name)
		}
		has(t, h, "Enter")
		for _, line := range strings.Split(h.Text(), "\n") {
			if strings.Contains(line, "╰") && strings.ContainsAny(line, "abcdefghijklmnopqrstuvwxyz") {
				t.Fatal(h.Text())
			}
		}
		h.Press("left", "enter")
		if e.title() != "My app" {
			t.Fatal(h.Text())
		}
	}
}
