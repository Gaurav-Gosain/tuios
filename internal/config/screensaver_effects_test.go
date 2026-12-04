package config

import (
	"slices"
	"testing"

	tfx "github.com/Gaurav-Gosain/tuiffects"
)

// The screen saver effects the config accepts are a copy of the names
// tuiffects registers. A new or renamed effect must reach the copy.
func TestScreensaverEffectsMatchTheEngine(t *testing.T) {
	want := append([]string{ScreensaverRandomEffect}, tfx.Names()...)
	if !slices.Equal(ScreensaverEffects, want) {
		t.Fatalf("config.ScreensaverEffects = %v\ntuiffects has %v", ScreensaverEffects, want)
	}
}
