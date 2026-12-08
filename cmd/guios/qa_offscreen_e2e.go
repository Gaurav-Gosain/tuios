//go:build guiose2e

package main

import (
	"os"
	"time"

	"github.com/Gaurav-Gosain/mygo"
)

func init() {
	if os.Getenv("GUIOS_QA_OFFSCREEN") != "1" {
		return
	}
	qaHidden = true
	qaPlace = func(o mygo.WindowOptions) mygo.WindowOptions {
		o.Position = &mygo.Point{X: 4000, Y: 60}
		o.Hidden = true
		o.Opacity = 0.01
		o.StateKey = ""
		return o
	}
	go func() {
		for {
			for _, w := range mygo.Windows() {
				if w.IsVisible() {
					w.SetOpacity(0.01)
					w.SetIgnoreMouseEvents(true)
					w.Hide()
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
}
