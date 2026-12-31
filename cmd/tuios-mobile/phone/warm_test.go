package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestFirstPagePreparesNextIcons(t *testing.T) {
	for _, tc := range []struct {
		name, icon string
		set        Settings
	}{
		{"pair", "keyboard", Settings{ChooseMode: true}},
		{"terminal", "ellipsis", Settings{OnlyTerminals: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New(&artBackend{}, Hooks{}, tc.set)
			tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{})
			defer tt.Close()
			path := "assets/icons/" + tc.icon + ".svg"
			iconMu.Lock()
			delete(icons, path)
			iconMu.Unlock()
			tt.Advance(waitsAfter)
			for range 12 {
				tt.Frame()
			}
			iconMu.Lock()
			ready := icons[path] != nil
			iconMu.Unlock()
			if !ready {
				t.Errorf("the first tap must still load %s", path)
			}
		})
	}
}
