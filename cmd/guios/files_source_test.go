package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

func TestMarkdownSourceAfterPreview(t *testing.T) {
	a := paletteTestApp()
	l := &fileLook{detected: true, kind: preview.Markdown, checking: true, md: &lookMD{}}
	fv := &fileView{look: l, rel: "Notes.md", pane: "p1"}
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Stretch).Children(func() {
			a.fileViewer(c, paletteFor(c), &a.st.Sessions[0], fv, 540)
		})
	}, 540, 430)
	tester.Frame()
	if !fv.fetched.IsZero() {
		t.Error("preview marked the source as read")
	}
	a.setView(l, 1)
	tester.Frame()
	if !tester.HasText(locales.FilesCantReadFile()) || !tester.HasText(locales.StatusDisconnected()) {
		t.Errorf("missing read error: %v", tester.Texts())
	}
	showFileText(fv, "# Notes\nRelease")
	tester.Frame()
	if fv.look.big != nil || !tester.HasText(locales.LookLines(2)+" · "+sizeText(0)) {
		t.Errorf("missing editor line count: %v", tester.Texts())
	}
}
