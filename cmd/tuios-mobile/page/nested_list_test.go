package page

import (
	"strings"
	"testing"
)

func TestEmptyParagraphAtTheListDepthLimit(t *testing.T) {
	const list = "<ul><li><p>First item</p><p> </p></li></ul>"
	html := strings.Repeat("<div>", deepest-1) + list + strings.Repeat("</div>", deepest-1)
	if got := HTML(html).Outline(); !strings.Contains(got, "First item") {
		t.Fatalf("The list lost the first item. %q", got)
	}
}
