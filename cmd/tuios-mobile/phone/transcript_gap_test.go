package phone

import (
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"testing"
)

func TestConversationContinuesAcrossEmptyPage(t *testing.T) {
	r := newTalk(t, 0, 320, 568, Hooks{})
	c := r.talk()
	c.conv.Take(appui.Page{Cursor: "one"})
	r.a.takeTalk(c, appui.Page{Cursor: "two", More: true}, "one", "")
	if !c.again || c.conv.Cursor() != "two" {
		t.Errorf("The phone stopped at the empty page. The next cursor is %q.", c.conv.Cursor())
	}
	for _, cursor := range []string{"two", ""} {
		r.a.takeTalk(c, appui.Page{Cursor: cursor, More: true, Entries: []appui.Entry{{ID: "1", Role: "assistant", Kind: "text", Text: "Already here"}}}, "two", "")
		if c.again {
			t.Errorf("The phone reads the same page again with cursor %q.", cursor)
		}
	}
}
