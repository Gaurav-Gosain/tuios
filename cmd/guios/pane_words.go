package main

import (
	"regexp"
	"strings"
)

var tuiWindowWord = regexp.MustCompile(`\b[Ww]indows?\b`)

var windowActions = map[string]bool{"screenshot_window": true}

func tuiDesc(action, desc string) string {
	if windowActions[action] || strings.Contains(desc, "window mode") || strings.Contains(desc, "window management") {
		return desc
	}
	return tuiWindowWord.ReplaceAllStringFunc(desc, func(w string) string {
		p := "pane"
		if w[0] == 'W' {
			p = "Pane"
		}
		if strings.HasSuffix(w, "s") {
			p += "s"
		}
		return p
	})
}
