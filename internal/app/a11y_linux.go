package app

import "github.com/Gaurav-Gosain/tuios/internal/a11y/atspi"

const a11yAvailable = true

func a11yReaderOn() bool { return atspi.ScreenReaderOn() }

func a11yStart() (a11yBridge, error) { return atspi.Start() }
