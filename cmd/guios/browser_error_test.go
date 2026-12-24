package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func TestBrowserErrorClose(t *testing.T) {
	a := paletteTestApp()
	tt := ui.NewTester(func(c *ui.Context) { a.browserError(c, paletteFor(c), &webEntry{err: "Offline"}) }, 360, 80)
	tt.Frame()
	if _, ok := tt.Find(locales.CommonClose()); !ok {
		t.Fatal("missing Close button")
	}
}
