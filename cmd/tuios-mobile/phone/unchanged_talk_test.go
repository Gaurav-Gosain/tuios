package phone

import (
	"errors"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestToolActivityDoesNotRewriteTheSameConversation(t *testing.T) {
	a := newSendRig(t, nil).a
	writes := 0
	fail := false
	a.Hooks.Keep = func(k string, data []byte) error {
		if k == keptTalks {
			writes++
			if fail {
				return errors.New("The disk is full.")
			}
		}
		return nil
	}
	c := a.talkOf(sendTo)
	say := func(id, kind, role, text string) {
		a.takeTalk(c, appui.Page{Cursor: id, Entries: []appui.Entry{{ID: id, Kind: kind, Role: role, Text: text}}}, c.conv.Cursor(), "")
	}
	say("1", "text", "user", "Check this")
	for i := 2; i < 32; i++ {
		say(itoa(i), "tool_result", "tool", "Working")
	}
	if writes != 1 {
		t.Errorf("One visible message caused %d saves.", writes)
	}
	writes = 0
	fail = true
	say("1", "text", "user", "Check that")
	fail = false
	say("32", "tool_result", "tool", "Done")
	if writes != 2 {
		t.Errorf("The edit and retry caused %d saves.", writes)
	}
}
