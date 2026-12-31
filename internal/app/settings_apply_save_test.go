package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestApplyPreservesSaveFailure(t *testing.T) {
	for _, saveFirst := range []bool{true, false} {
		var m OS
		calls := 0
		m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
			calls++
			return json.RawMessage("{}"), nil
		}
		want := errors.New("write failed")
		saved := m.queueSettingsSave(func() (config.WriteNote, error) { return config.WriteNote{}, want })
		apply := m.applyConfigCmd()
		var saveErr error
		if saveFirst {
			_, saveErr = saved()
		}
		got := apply().(ConfigAppliedMsg)
		if !saveFirst {
			_, saveErr = saved()
		}
		if !errors.Is(got.Err, want) || !errors.Is(saveErr, want) || calls != 0 {
			t.Fatalf("Saved first %t, save error %v, apply error %v, calls %d", saveFirst, saveErr, got.Err, calls)
		}
		retry := m.queueSettingsSave(func() (config.WriteNote, error) { return config.WriteNote{Kept: []string{"a.toml"}}, nil })
		got = m.applyConfigCmd()().(ConfigAppliedMsg)
		note, err := retry()
		if got.Err != nil || err != nil || calls != 1 || note.Empty() {
			t.Fatalf("Retry failed. Save error %v, apply error %v, calls %d, note %v", err, got.Err, calls, note)
		}
	}
}
