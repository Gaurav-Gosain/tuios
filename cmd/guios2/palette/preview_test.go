package palette

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestSplitPreviewUpdatesWithSelection(t *testing.T) {
	r := setup(t)
	r.search(t, "split right")
	if !r.tt.HasText("Open a shell beside this one.") {
		t.Fatalf("split preview description missing in %q", r.tt.Texts())
	}
	right := BuildPreview(r.st, &Item{Key: "pane.split.right", Kind: KindCommand, Title: "Split pane right"}, previewBoxW, previewBoxH)
	if !right.HasDiagram || len(right.Cells) != 3 {
		t.Fatalf("split right preview: %+v", right)
	}
	added := 0
	for _, c := range right.Cells {
		if c.Added && c.Highlight {
			added++
		}
	}
	if added != 1 {
		t.Fatalf("split right preview has %d highlighted new panes, want 1", added)
	}
	down := BuildPreview(r.st, &Item{Key: "pane.split.down", Kind: KindCommand, Title: "Split pane down"}, previewBoxW, previewBoxH)
	if !down.HasDiagram || len(down.Cells) != 3 {
		t.Fatalf("split down preview: %+v", down)
	}
	if down.Cells[1].Rect.Y == right.Cells[1].Rect.Y && down.Cells[1].Rect.X == right.Cells[1].Rect.X {
		t.Fatalf("split down did not change new pane geometry relative to split right")
	}
	zoom := BuildPreview(r.st, &Item{Key: "pane.zoom", Kind: KindCommand, Title: "Zoom pane"}, previewBoxW, previewBoxH)
	if !zoom.HasDiagram || len(zoom.Cells) != 1 || !zoom.Cells[0].Highlight {
		t.Fatalf("zoom preview: %+v", zoom)
	}
	r.tt.Key(0, ui.KeyDown)
	r.tt.Frame()
	if !r.tt.HasText("Run command") {
		t.Fatalf("footer missing Run command in %q", r.tt.Texts())
	}
}
