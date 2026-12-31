package app

import (
	"testing"

	"tuios.dev/ui"
)

func TestMarkdownNarrowPreviewFocus(t *testing.T) {
	m := New(140, 40)
	m.Show(PageIndex("markdown"), 0, 0)
	draw := func() {
		f := m.Frame()
		f.Begin(ShotTime)
		m.Draw(f)
		f.End()
	}
	draw()
	d := m.demo(m.page).(*markdownDemo)
	d.Update(ui.Click(d.srcR.X+3, d.srcR.Y+3))
	if !d.editing {
		t.Fatal("The source did not get focus.")
	}
	before := d.src.Value()
	m.host.Resize(80, 30)
	draw()
	d.Update(ui.Key("tab"))
	if d.split || d.editing || !d.doc.Focused || d.src.Value() != before {
		t.Fatal("Tab still edits the hidden source.")
	}
}
