package phone

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
	"testing"
)

func TestConversationPictureHasAnOwner(t *testing.T) {
	r := newTalk(t, 0, 320, 568, Hooks{})
	c := r.talk()
	c.conv.Take(appui.Page{Cursor: "one", Entries: []appui.Entry{{ID: "0-1", Kind: "text", Role: "user", Image: &transcriptview.Image{Width: 10, Height: 10}}}})
	c.seen.AgentSessionID = "first"
	old := r.a.talkPicturesOf(c)[0]
	r.a.pictures.of(old.id).bitmap = new(ui.Bitmap)
	if old.small() == nil {
		t.Fatal("The first conversation lost its picture.")
	}
	c.seen.AgentSessionID = "next"
	next := r.a.talkPicturesOf(c)[0]
	if next.small() != nil {
		t.Fatal("The second conversation shows the first picture.")
	}
}
