package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func keybindsPreset(name string) error {
	load := loadConfigForEdit
	if name == "" {
		load = readKeybindConfig
	}
	cfg, err := load()
	if err != nil {
		return err
	}
	current := cfg.Keybindings.Preset
	if current == "" {
		current = config.PresetTuios
	}
	if name == "" {
		fmt.Printf("%s (leader %s)\n", current, cfg.Keybindings.LeaderKey)
		return nil
	}
	info, err := config.PresetInfo(name)
	if err != nil {
		return &diagnosticError{
			What: err.Error() + ".",
			Fix:  "Run `tuios keybinds preset list` for the presets.",
		}
	}
	if name == current {
		fmt.Printf("The %s keys are in use already.\n", name)
		return nil
	}
	cfg.Keybindings.Preset = name
	if name == config.PresetTuios {
		cfg.Keybindings.Preset = ""
	}
	cfg.Keybindings.LeaderKey = ""
	note, err := config.SaveUserConfig(cfg)
	if err != nil {
		return errfmt.Errorf("failed to save config: %w", err)
	}
	printWriteNote(note)
	leader := config.DefaultKeybindingsFor(name).LeaderKey
	fmt.Printf("The %s keys are in use. The leader is %s.\n", name, leader)
	if name != config.PresetTuios {
		if !info.Direct {
			fmt.Printf("Press %s then ctrl+t for the tuios keys that %s moved.\n", leader, name)
		}
		fmt.Printf("Run `tuios keybinds cheatsheet` to see what changed.\n")
	}
	return nil
}

func keybindsPresetList() error {
	for _, name := range config.Presets() {
		about, err := config.PresetInfo(name)
		if err != nil {
			return err
		}
		leader := config.DefaultKeybindingsFor(name).LeaderKey
		samples := make([]string, len(about.Samples))
		for i, s := range about.Samples {
			samples[i] = s
			if !about.Direct {
				samples[i] = leader + " " + s
			}
		}
		fmt.Printf("%-8s %-24s %s\n", name, about.Summary, strings.Join(samples, "   "))
	}
	return nil
}

func keybindsPresetShow(name string) error {
	data, err := config.PresetSource(name)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(data)
	return err
}

func keybindsCheatSheet(name string, asJSON bool) error {
	if name == "" {
		cfg, err := readKeybindConfig()
		if err != nil {
			return err
		}
		name = cfg.Keybindings.Preset
	}
	if name == "" || name == config.PresetTuios {
		return &diagnosticError{
			What: "The tuios keys are in use, so there is no cheat sheet to show.",
			Fix:  "Run `tuios keybinds cheatsheet tmux` to see the tmux preset.",
		}
	}
	sheet, err := config.PresetCheatSheet(name)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(sheet)
	}
	if sheet.Model != "" {
		fmt.Println(sheet.Model)
		fmt.Println()
	}
	section := func(title string, lines []config.CheatSheetLine) {
		if title != "" {
			fmt.Println(title)
		}
		for _, l := range lines {
			if len(l.Keys) > 26 {
				fmt.Printf("  %s\n  %-26s %s\n", l.Keys, "", l.Does)
				continue
			}
			fmt.Printf("  %-26s %s\n", l.Keys, l.Does)
		}
		fmt.Println()
	}
	section("Same keys", sheet.Same)
	if len(sheet.Moved) > 0 {
		fmt.Println("Keys that moved")
		fmt.Println("  A moved key keeps its letter. Press it after the tuios menu key.")
		section("", sheet.Moved)
	}
	fmt.Println("Keys tuios does not have")
	for _, m := range sheet.Missing {
		fmt.Println("  " + m)
	}
	for _, n := range sheet.Notes {
		fmt.Println()
		fmt.Println(n)
	}
	return nil
}
