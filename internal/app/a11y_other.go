//go:build !linux

package app

const a11yAvailable = false

func a11yReaderOn() bool { return false }

func a11yStart() (a11yBridge, error) { return nil, nil }
