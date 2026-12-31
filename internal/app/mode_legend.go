package app

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func (m *OS) modeLegend() []overlay.Hint {
	if m.hints != nil {
		return m.hintsLegend()
	}
	if m.paneLabels != nil {
		return paneLabelsLegend()
	}
	if fw := m.GetFocusedWindow(); fw.CopyModeVisible() {
		return m.copyModeHelp(fw)
	}
	return nil
}

func (m *OS) hintsLegend() []overlay.Hint {
	legend := []overlay.Hint{
		{Key: "label", Label: "copy", Priority: overlay.HintEssential},
		{Key: "shift+label", Label: "type"},
	}
	if m.hintsConfig().OpenEnabled() {
		legend = append(legend, overlay.Hint{Key: "ctrl+label", Label: "open"})
	}
	return append(legend,
		overlay.Hint{Key: hintsHelpKey, Label: "help", Priority: overlay.HintEssential},
		overlay.Hint{Key: "esc", Label: "cancel"},
	)
}

func paneLabelsLegend() []overlay.Hint {
	return []overlay.Hint{
		{Key: "label", Label: "focus pane", Priority: overlay.HintEssential},
		{Key: "backspace", Label: "undo key", Priority: overlay.HintOptional},
		{Key: "esc", Label: "cancel", Priority: overlay.HintEssential},
	}
}

func (m *OS) copyModeExitKey() string {
	if m.KeybindRegistry == nil {
		return ""
	}
	keys := m.KeybindRegistry.Keys(config.TableCopyMode, config.ActionCopyModeExit)
	if len(keys) == 0 {
		return ""
	}
	if keys[0] == "enter" {
		return overlay.EnterKey()
	}
	return keys[0]
}

func (m *OS) copyModeKeys(action string) []string {
	if m.KeybindRegistry == nil {
		return config.DefaultConfig().Keybindings.CopyMode[action]
	}
	return m.KeybindRegistry.Keys(config.TableCopyMode, action)
}

func (m *OS) copyModeLegend(state terminal.CopyModeState) []overlay.Hint {
	return copyModeLegend(state, m.copyModeExitKey(), m.copyModeKeys, m.GetRenderWidth() <= 80)
}

func copyModeLegend(state terminal.CopyModeState, exit string, keys func(string) []string, compact bool) []overlay.Hint {
	if keys == nil {
		def := config.DefaultConfig().Keybindings.CopyMode
		keys = func(action string) []string { return def[action] }
	}
	key := func(actions ...string) string {
		var out []string
		for _, action := range actions {
			if k := keys(action); len(k) > 0 {
				out = append(out, k[0])
			}
		}
		return strings.Join(out, "/")
	}
	cancel := keys(config.ActionCopyModeCancel)
	esc := ""
	if len(cancel) > 0 {
		esc = cancel[len(cancel)-1]
	}
	quitKeys := cancel
	if exit != "" && len(cancel) > 0 {
		quitKeys = append(append(slices.Clone(cancel[:1]), exit), cancel[1:]...)
	} else if exit != "" {
		quitKeys = []string{exit}
	}
	if compact && len(quitKeys) > 1 {
		quitKeys = quitKeys[:1]
	}
	quit := strings.Join(quitKeys, "/")
	search := key(config.ActionCopyModeSearchForward)
	next := key(config.ActionCopyModeSearchNext, config.ActionCopyModeSearchPrevious)
	yank := key(config.ActionCopyModeYank)
	set := func(h []overlay.Hint) []overlay.Hint {
		return sortx.DeleteFunc(h, func(x overlay.Hint) bool { return x.Key == "" })
	}
	exitYank := overlay.Hint{Key: exit, Label: "yank and quit", Priority: overlay.HintOptional}
	visual := func(h []overlay.Hint) []overlay.Hint {
		if exit == "" {
			return set(h)
		}
		for i := range h {
			if h[i].Label == "cancel" {
				return set(append(h[:i:i], append([]overlay.Hint{exitYank}, h[i:]...)...))
			}
		}
		return set(append(h, exitYank))
	}
	switch state {
	case terminal.CopyModeNormal:
		return set([]overlay.Hint{
			{Key: "hjkl", Label: "move", Priority: overlay.HintOptional},
			{Key: "w/b/e", Label: "word", Priority: overlay.HintOptional},
			{Key: key(config.ActionCopyModeFindChar, config.ActionCopyModeTillChar), Label: "char", Priority: overlay.HintOptional},
			{Key: search, Label: "search"},
			{Key: next, Label: "next", Priority: overlay.HintOptional},
			{Key: key(config.ActionCopyModeSelect), Label: "select"},
			{Key: key(config.ActionCopyModeSelectBlock), Label: "block", Priority: overlay.HintOptional},
			{Key: yank, Label: "yank", Priority: overlay.HintEssential},
			{Key: quit, Label: "quit", Priority: overlay.HintEssential},
			{Key: "ctrl+c", Label: "quit", Priority: overlay.HintOptional},
		})
	case terminal.CopyModeSearch:
		return []overlay.Hint{
			{Key: "type", Label: "search", Priority: overlay.HintOptional},
			{Key: next, Label: "next"},
			{Key: overlay.EnterKey(), Label: "done", Priority: overlay.HintEssential},
			{Key: "esc", Label: "cancel"},
			{Key: "ctrl+c", Label: "quit", Priority: overlay.HintOptional},
		}
	case terminal.CopyModeVisualChar:
		return visual([]overlay.Hint{
			{Key: "hjkl", Label: "extend"},
			{Key: "w/b/e", Label: "word", Priority: overlay.HintOptional},
			{Key: "%", Label: "bracket", Priority: overlay.HintOptional},
			{Key: yank, Label: "yank", Priority: overlay.HintEssential},
			{Key: esc, Label: "cancel"},
			{Key: "ctrl+c", Label: "quit", Priority: overlay.HintOptional},
		})
	case terminal.CopyModeVisualBlock:
		return visual([]overlay.Hint{
			{Key: "hjkl", Label: "extend"},
			{Key: key(config.ActionCopyModeSwapEnds), Label: "corner", Priority: overlay.HintOptional},
			{Key: yank, Label: "yank", Priority: overlay.HintEssential},
			{Key: esc, Label: "cancel"},
			{Key: "ctrl+c", Label: "quit", Priority: overlay.HintOptional},
		})
	case terminal.CopyModeVisualLine:
		return visual([]overlay.Hint{
			{Key: "jk", Label: "extend"},
			{Key: yank, Label: "yank", Priority: overlay.HintEssential},
			{Key: esc, Label: "cancel"},
			{Key: "ctrl+c", Label: "quit", Priority: overlay.HintOptional},
		})
	}
	return nil
}

func modeLegendWidth(legend []overlay.Hint) int {
	if len(legend) == 0 {
		return 0
	}
	return overlay.HintStripWidth(legend) + 2
}

func renderModeLegend(legend []overlay.Hint, width int, pal *chromekit.Palette) string {
	strip, w := overlay.FitHintStrip(legend, width-2, pal.Panel, pal)
	if w == 0 {
		return ""
	}
	pad := overlay.PlainText(pal.Panel, " ")
	return pad + strip + pad
}
