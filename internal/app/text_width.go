package app

import (
	"sync"

	"charm.land/lipgloss/v2"
)

const (
	textWidthMax   = 1024
	textWidthBytes = 1024
)

var textWidths = struct {
	sync.Mutex
	m map[string]int
}{}

func textWidth(s string) int {
	if s == "" {
		return 0
	}
	if len(s) > textWidthBytes {
		return lipgloss.Width(s)
	}
	textWidths.Lock()
	w, ok := textWidths.m[s]
	textWidths.Unlock()
	if ok {
		return w
	}
	w = lipgloss.Width(s)
	textWidths.Lock()
	if textWidths.m == nil || len(textWidths.m) >= textWidthMax {
		textWidths.m = make(map[string]int, 256)
	}
	textWidths.m[s] = w
	textWidths.Unlock()
	return w
}
