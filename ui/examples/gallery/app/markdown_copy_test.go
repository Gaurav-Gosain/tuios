package app

import (
	"testing"

	"tuios.dev/ui"
)

func TestMarkdownSourceCopy(t *testing.T) {
	d := newMarkdownDemo().(*markdownDemo)
	d.split = true
	d.focus(true)
	d.Update(ui.Key("ctrl+a"))
	if a := d.Update(ui.Key("ctrl+c")); a.Kind != ui.Copy || a.Text != d.src.Value() {
		t.Fatalf("Got action %v with %d characters.", a.Kind, len(a.Text))
	}
}
