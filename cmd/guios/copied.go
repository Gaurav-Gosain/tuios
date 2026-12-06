package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

const copiedFor = 1500 * time.Millisecond

func (a *App) copyFrom(c *ui.Context, key, text string) {
	a.copyText, a.copyQuiet = text, true
	a.copiedKey, a.copiedAt = key, c.Now()
	c.Invalidate()
}

func (a *App) copiedNow(c *ui.Context, key string) bool {
	if key == "" || key != a.copiedKey {
		return false
	}
	left := copiedFor - c.Now().Sub(a.copiedAt)
	if left <= 0 {
		a.copiedKey = ""
		return false
	}
	c.After(left)
	return true
}
