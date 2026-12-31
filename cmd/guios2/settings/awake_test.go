package settings

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestKeepAwakeReadsWithoutWriting(t *testing.T) {
	for _, mode := range config.KeepAwakeModes {
		var writes []string
		w := &Window{d: Deps{KeepAwakeMode: func() string { return mode }, SetKeepAwake: func(s string) { writes = append(writes, s) }}}
		tt := ui.NewTester(w.keepAwakeControl, 680, 100)
		tt.Frame()
		if len(writes) > 0 {
			t.Errorf("opening %s wrote %v", mode, writes)
		}
		if mode != config.KeepAwakeOff {
			if err := tt.Click(locales.KeepAwakeOff()); err != nil {
				t.Error(err)
			}
			tt.Frame()
			if len(writes) != 1 || writes[0] != config.KeepAwakeOff {
				t.Errorf("turning off %s wrote %v", mode, writes)
			}
		}
		tt.Close()
	}
}
