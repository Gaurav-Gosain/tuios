package sidebar

import "testing"

func TestShortSidebarKeepsSettingsVisible(t *testing.T) {
	tt, _, _, _ := setup(t, 40)
	tt.Resize(600, 320)
	tt.Frame()
	b, ok := tt.Find("Settings")
	if !ok || b.Y+b.H > 320 || b.H < 20 {
		t.Errorf("settings %v", b)
	}
}
