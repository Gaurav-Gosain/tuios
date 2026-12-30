package theme

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/diffview"
)

func TestExpandTabsFourColumns(t *testing.T) {
	got, pos := ExpandTabs("\tfunc a()\t{\t}", TabWidth)
	if got != "    func a()    {   }" {
		t.Fatalf("got %q, want 4-col tab stops", got)
	}
	if len(pos) != len("\tfunc a()\t{\t}")+1 {
		t.Fatalf("pos len=%d", len(pos))
	}
	if pos[1] != 4 {
		t.Fatalf("pos[1]=%d, want 4", pos[1])
	}
}

func TestCodeSpansPreservesTextAndColors(t *testing.T) {
	lines := []string{"\tfunc main() { return }"}
	spans := diffview.Highlight("main.go", lines)
	if len(spans) != 1 || len(spans[0]) == 0 {
		t.Fatalf("expected syntax spans from diffview.Highlight")
	}
	runs := CodeSpans(lines[0], spans[0])
	var joined strings.Builder
	for _, r := range runs {
		joined.WriteString(r.Text)
	}
	want := "    func main() { return }"
	if joined.String() != want {
		t.Fatalf("joined=%q, want %q", joined.String(), want)
	}
	if len(runs) < 3 {
		t.Fatalf("expected multiple colored spans, got %d", len(runs))
	}
}
