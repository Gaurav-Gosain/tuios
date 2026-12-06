package main

import (
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func init() {
	for _, id := range []string{"open_keybind_presets", "look_picker"} {
		idActions[id] = true
		nativeActions[id] = true
	}
}

func (a *App) choosePreset() {
	cur := config.PresetTuios
	if cfg, err := config.LoadUserConfig(); err == nil && cfg.Keybindings.Preset != "" {
		cur = cfg.Keybindings.Preset
	}
	var items []paletteItem
	for _, name := range config.Presets() {
		about, _ := config.PresetInfo(name)
		detail := about.Summary
		if name == cur {
			detail = locales.KeysPresetInUse(detail)
		}
		items = append(items, paletteItem{title: name, detail: detail, run: func() { a.applyPreset(name) }})
	}
	a.openPalette()
	a.pal.custom, a.pal.customLabel = items, locales.KeysPresetsLabel()
}

func (a *App) applyPreset(name string) {
	go func() {
		err := savePreset(name)
		a.update(func() {
			if err != nil {
				a.toast(locales.KeysPresetFailed(err.Error()))
				return
			}
			a.loadKeys()
			a.toast(locales.KeysPresetApplied(name))
		})
	}()
}

func savePreset(name string) error {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return err
	}
	kb := &cfg.Keybindings
	if name == config.PresetTuios {
		name = ""
	}
	if kb.Preset == name {
		return nil
	}
	kb.Preset, kb.LeaderKey = name, ""
	_, err = config.SaveUserConfig(cfg)
	return err
}

func (a *App) openLookPicker() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	exe := "tuios"
	if !a.hostOf(s.ID).remote() {
		exe = cli.Tuios
	}
	a.split(s, proto.CreateParams{Split: a.focusOf(s), Direction: "down", Command: []string{exe, "look", "pick", "--hold"}})
}
