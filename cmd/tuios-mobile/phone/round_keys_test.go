package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestStartAfterResize(t *testing.T) {
	for _, mod := range []ui.Modifiers{ui.Cmd, ui.Ctrl} {
		r := openNew(t, aTablet)
		r.shows("web")
		r.tap(newField)
		r.Type("Check the tests")
		r.Resize(512, 768)
		r.settle()
		if active, _ := r.TextInputActive(); !active {
			t.Error("The field lost focus.")
		}
		r.Key(mod, ui.KeyEnter)
		r.settle()
		if len(r.called("start-agent")) != 1 {
			t.Errorf("Modifier %v sent %d requests.", mod, len(r.called("start-agent")))
		}
	}
}
