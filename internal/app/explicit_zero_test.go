package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestExplicitZeroIsNotTheDefault(t *testing.T) {
	m := searchOS(t)
	for _, p := range []string{
		"screenshot.padding", "screenshot.radius", "appearance.border_gradient_angle",
		"notifications.agent.settle_seconds", "notifications.agent.sound_cooldown_seconds",
	} {
		item := m.registryItem(p)
		if m.settingDiffers(&item) {
			t.Fatalf("%s differs before the edit", p)
		}
		if err := config.SetOptionValue(m.UserConfig, p, "0"); err != nil {
			t.Fatal(err)
		}
		if m.optionEffective(p) != "0" || !m.settingDiffers(&item) {
			t.Errorf("%s shows %q", p, m.optionEffective(p))
		}
	}
}
