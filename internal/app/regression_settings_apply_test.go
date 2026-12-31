package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestApplyPreservesNewSettingsChange(t *testing.T) {
	m := &OS{UserConfig: config.DefaultConfig()}
	m.SetInboxVerbCaller(func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	}, nil)
	const path = "agents.mail.archive"
	write := func(value string) {
		if !m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.SetFileKeyText(cfg, path, value) }) {
			t.Fatal("The setting did not change.")
		}
	}
	write("false")
	reply := m.applyConfigCmd()().(ConfigAppliedMsg)
	write("true")
	m.handleConfigApplied(reply)
	if !m.configApplyPending {
		t.Fatal("The first reply hid the second change.")
	}
	m.handleConfigApplied(m.applyConfigCmd()().(ConfigAppliedMsg))
	if m.configApplyPending {
		t.Fatal("The second reply did not clear the change.")
	}
}
