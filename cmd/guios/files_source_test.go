package main

import (
	"path/filepath"
	"testing"
	"time"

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

func TestReopenedSourceReadsDisk(t *testing.T) {
	a := paletteTestApp()
	fv := &fileView{path: filepath.Join(t.TempDir(), "notes.txt"), pane: "p1", fetched: time.Now()}
	showFileText(fv, "old")
	tt := ui.NewTester(func(c *ui.Context) { a.fileViewer(c, paletteFor(c), &a.st.Sessions[0], fv, 540) }, 540, 430)
	tt.Frame()
	defer fv.look.close()
	fv.look.detected = true
	fv.look.kind = preview.Text
	tt.Frame()
	if fv.err != locales.StatusDisconnected() {
		t.Fatal("reopened preview skipped the read")
	}
}

func TestReopenedSourceNarrowMeta(t *testing.T) {
	a := paletteTestApp()
	l := &fileLook{detected: true, kind: preview.Markdown, view: 1, size: 12345}
	fv := &fileView{look: l, rel: "orders.md", pane: "p1"}
	showFileText(fv, "# Orders\nExport\n")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Stretch).Children(func() { a.fileViewer(c, paletteFor(c), &a.st.Sessions[0], fv, 268) })
	}, 268, 300)
	tt.Frame()
	source, ok := tt.Find(locales.LookViewSource())
	meta, found := tt.Find(a.lookMeta(fv))
	if !ok || !found || meta.Y < source.Y+source.H {
		t.Errorf("source %v metadata %v", source, meta)
	}
}
