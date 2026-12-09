//go:build guiose2e

package main

import (
	"fmt"
	"os"
	"time"

	"github.com/Gaurav-Gosain/mygo"
)

func init() {
	if os.Getenv("GUIOS_QA_OFFSCREEN") != "1" {
		return
	}
	qaPlace = func(o mygo.WindowOptions) mygo.WindowOptions {
		if o.StateKey != "" {
			fmt.Sscanf(os.Getenv("GUIOS_QA_SIZE"), "%dx%d", &o.Width, &o.Height)
		}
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
