package input

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

var parkedCopyKeys = map[string]bool{
	"/": true, "?": true, "n": true, "N": true, "ctrl+l": true,
	"q": true, "esc": true, "i": true, "ctrl+c": true,
}

func handleMultiCopyKey(msg tea.KeyPressMsg, o *app.OS, focused *terminal.Window) (*app.OS, tea.Cmd) {
	mc := o.MultiCopy
	if mc.Save != nil {
		return handleMultiCopySaveKey(msg, o)
	}

	windows := o.MultiCopyWindows()
	lead := o.MultiCopyLead(focused)
	lcm := lead.CopyMode
	leadState := lcm.State
	k := copyKey(msg, o)
	allParked := o.MultiCopyAllParked()

	if leadState != terminal.CopyModeSearch && !waitingForChar(lcm) {
		switch action := copyModeAction(msg, o); action {
		case config.ActionCopyModeSinglePane:
			for _, w := range windows {
				if w.CopyMode != nil {
					w.CopyMode.PendingCount = 0
				}
			}
			o.NoteAction(action)
			o.SingleCopyMode(focused)
			return o, nil
		case config.ActionCopyModeAllPanes:
			o.NoteAction(action)
			return o, nil
		}
		inVisual := leadState.InVisual()
		pipe, isPipe := copyPipeKey(msg, o, lcm)
		exitYank := inVisual && copyModeAction(msg, o) == config.ActionCopyModeExit
		appendAll := copyModeAction(msg, o) == config.ActionCopyModeAppend
		wholeSet := appendAll || isPipe || exitYank || k == "tab" || k == "y" || k == "Y" || (k == "c" && inVisual)
		if wholeSet {
			for _, w := range windows {
				if w.CopyMode != nil {
					w.CopyMode.PendingCount = 0
				}
			}
		}
		switch {
		case isPipe:
			panes, reads, skipped, selected := collectMultiCopy(o, windows)
			if len(panes) == 0 {
				o.ShowNotification(fmt.Sprintf("No pane has a selection. Press v or V to select, then press %s.", pipe.Key), "warning", o.Settings.NotificationDuration)
				return o, nil
			}
			cmd := yankMultiCopy(o, panes, reads, skipped, &pipe)
			for _, w := range selected {
				w.CopyMode.State = terminal.CopyModeNormal
				w.InvalidateCache()
			}
			if pipe.Cancel {
				o.ExitMultiCopyMode()
			}
			return o, cmd
		case k == "tab":
			o.CycleMultiCopyFormat()
			return o, nil
		case exitYank:
			panes, reads, skipped, _ := collectMultiCopy(o, windows)
			cmd := yankMultiCopy(o, panes, reads, skipped, nil)
			o.ExitMultiCopyMode()
			return o, cmd
		case appendAll || k == "y" || (k == "c" && inVisual):
			panes, reads, skipped, selected := collectMultiCopy(o, windows)
			var cmd tea.Cmd
			if appendAll && len(panes) != 0 {
				o.NoteAction(config.ActionCopyModeAppend)
				cmd = o.AppendMultiCopy(panes, reads, leadState == terminal.CopyModeVisualLine)
			} else {
				cmd = yankMultiCopy(o, panes, reads, skipped, nil)
			}
			for _, w := range selected {
				w.CopyMode.State = terminal.CopyModeNormal
				w.InvalidateCache()
			}
			return o, cmd
		case k == "Y":
			panes, reads, _, _ := collectMultiCopy(o, windows)
			if len(reads) > 0 {
				return o, o.ReadMultiCopySave(panes, reads)
			}
			o.OpenMultiCopySave(panes)
			return o, nil
		}
	}

	var leadFx *copyModeEffects
	for _, w := range windows {
		if !w.InCopyMode() {
			continue
		}
		if o.MultiCopyParked(w.ID) && (w != lead || allParked) {
			takes := leadState == terminal.CopyModeSearch ||
				(leadState == terminal.CopyModeNormal && (parkedCopyKeys[k] || copyModeAction(msg, o) == config.ActionCopyModeExit)) ||
				(leadState.InVisual() && (k == "/" || k == "?" || k == "ctrl+c" || w.CopyMode.State.InVisual() && (k == "esc" || k == "q")))
			if !takes {
				continue
			}
		}
		fx := &copyModeEffects{returnMode: copyReturnMode(o)}
		dispatchCopyModeKey(msg, copyModeAction(msg, o), w, fx, &o.Settings)
		if w == lead {
			leadFx = fx
			continue
		}
		if fx.invalidate {
			w.InvalidateCache()
		}
	}
	if leadFx == nil {
		leadFx = &copyModeEffects{}
	}

	if leadFx.exitCopyMode {
		o.ExitMultiCopyMode()
		leadFx.exitCopyMode = false
		return leadFx.apply(o, lead)
	}

	o.SetMultiCopyParked(multiCopySearchMisses(windows))

	if leadState == terminal.CopyModeSearch && lead.CopyMode.State == terminal.CopyModeNormal && lead.CopyMode.SearchQuery() != "" {
		matched, total := o.MultiCopyMatched()
		leadFx.notifications = nil
		leadFx.ShowNotification(fmt.Sprintf("%s%s: found in %d of %d panes", searchPrompt(lead.CopyMode.SearchBackward), lead.CopyMode.SearchQuery(), matched, total),
			"info", o.Settings.NotificationDuration)
	}
	return leadFx.apply(o, lead)
}

func multiCopySearchMisses(windows []*terminal.Window) map[string]bool {
	var miss map[string]bool
	for _, w := range windows {
		cm := w.CopyMode
		if cm == nil || !cm.Active || cm.SearchQuery() == "" || len(cm.SearchMatches) > 0 {
			continue
		}
		if miss == nil {
			miss = make(map[string]bool)
		}
		miss[w.ID] = true
	}
	return miss
}

func collectMultiCopy(o *app.OS, windows []*terminal.Window) (panes []app.MultiCopyPane, reads map[int]app.CopySource, skipped int, selected []*terminal.Window) {
	for _, w := range windows {
		if o.MultiCopyParked(w.ID) {
			skipped++
			continue
		}
		text, read := windowSelection(w)
		if !w.HasSelection() {
			skipped++
			continue
		}
		if read != nil {
			if reads == nil {
				reads = make(map[int]app.CopySource)
			}
			reads[len(panes)] = read
		}
		panes = append(panes, o.MultiCopyPaneFor(w, text))
		selected = append(selected, w)
	}
	return panes, reads, skipped, selected
}

func yankMultiCopy(o *app.OS, panes []app.MultiCopyPane, reads map[int]app.CopySource, skipped int, pipe *config.CopyPipeBinding) tea.Cmd {
	switch {
	case len(reads) > 0:
		return o.ReadMultiCopy(panes, reads, skipped, pipe)
	case pipe != nil:
		return o.PipeMultiCopy(panes, skipped, *pipe)
	default:
		return o.YankMultiCopy(panes, skipped)
	}
}

func handleMultiCopySaveKey(msg tea.KeyPressMsg, o *app.OS) (*app.OS, tea.Cmd) {
	s := o.MultiCopy.Save
	key := msg.Key()
	switch {
	case key.Code == tea.KeyEnter || key.Code == tea.KeyKpEnter:
		ids := make(map[string]bool, len(s.Panes))
		for _, p := range s.Panes {
			ids[p.WindowID] = true
		}
		if o.CommitMultiCopySave() {
			for _, w := range o.MultiCopyWindows() {
				if ids[w.ID] && w.HasSelection() {
					w.CopyMode.State = terminal.CopyModeNormal
					w.InvalidateCache()
				}
			}
		}
	case key.Code == tea.KeyEscape:
		o.CancelMultiCopySave()
	case commandKey(msg) == "ctrl+c":
		o.ExitMultiCopyMode()
		o.ShowNotification(copyReturnMode(o), "info", o.Settings.NotificationDuration)
	case key.Code == tea.KeyTab:
		o.CycleMultiCopyFormat()
	default:
		o.MultiCopySaveKey(msg.String(), key.Text)
	}
	return o, nil
}
