package tutor

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/learn"
)

func TestTutorResumeAfterTheFinishTimer(t *testing.T) {
	for _, key := range []string{"enter", "esc", "f2"} {
		m := &Model{scr: scrLesson, finished: &finishInfo{}, queue: &eventQueue{}, tour: &learn.Model{OS: &app.OS{}}}
		m.openPause()
		m.Update(finishMsg{gen: m.finishGen})
		m.onMenuKey(key)
		if m.scr != scrFinish || m.sel != 0 {
			t.Errorf("The key %q did not return to the result.", key)
		}
		m.scr, m.finished = scrLesson, nil
		m.openPause()
		m.onMenuKey(key)
		if m.scr != scrLesson {
			t.Errorf("The key %q did not resume the unfinished lesson.", key)
		}
	}
}
