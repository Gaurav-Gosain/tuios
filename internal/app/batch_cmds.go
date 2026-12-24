package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

//go:noinline
func batchCmds(cmds ...tea.Cmd) tea.Cmd {
	return tea.Batch(cmds...)
}

//go:noinline
func appendHint(h []overlay.Hint, key, label string) []overlay.Hint {
	if key == "" {
		return h
	}
	return append(h, overlay.Hint{Key: key, Label: label})
}

//go:noinline
func firstTableKey(reg *config.KeybindRegistry, table config.Table, action string) string {
	keys := reg.Keys(table, action)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

//go:noinline
func pairKeys(reg *config.KeybindRegistry, table config.Table, a, b string) string {
	ak, bk := reg.Keys(table, a), reg.Keys(table, b)
	if len(ak) == 0 || len(bk) == 0 {
		return ""
	}
	return ak[0] + " " + bk[0]
}
