package phone

import (
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"testing"
)

func TestSameLengthConversationUpdate(t *testing.T) {
	r := openTalk(t, 1, 320, 568)
	r.a.change(func() {
		r.a.takeTalk(r.talk(), appui.Page{Reset: true, Cursor: "two", Entries: []appui.Entry{{ID: "1", Role: "assistant", Kind: "text", Text: "Line 9999."}}}, "1", "")
	})
	r.settle()
	if r.HasText(lineOf(1)) || !r.HasText("Line 9999.") {
		t.Fatalf("The phone shows the previous reply after a reset. %q", r.Texts())
	}
}
