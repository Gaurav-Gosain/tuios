package input

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

type overCopy struct {
	cm    *terminal.CopyMode
	grid  terminal.CopyGrid
	end   func()
	text  func(start, end terminal.Position, line, block bool) string
	flash func(start, end terminal.Position, line, block bool)
}

func (oc overCopy) selection() string {
	cm := oc.cm
	if !cm.State.InVisual() {
		return ""
	}
	if oc.text != nil {
		return oc.text(cm.VisualStart, cm.VisualEnd, cm.State == terminal.CopyModeVisualLine, cm.State == terminal.CopyModeVisualBlock)
	}
	return vt.StripSixelMarkers(extractVisualText(cm, oc.grid))
}

func runOverCopyKey(msg tea.KeyPressMsg, o *app.OS, oc overCopy) (*app.OS, tea.Cmd) {
	cm := oc.cm
	if pipe, ok := copyPipeKey(msg, o, cm); ok {
		return overCopyPipe(o, oc, pipe)
	}
	fx := &copyModeEffects{}
	state := cm.State
	runCopyModeKey(msg, copyModeAction(msg, o), cm, oc.grid, fx, &o.Settings)
	if fx.appends && oc.text != nil && state.InVisual() {
		fx.appendText = oc.text(cm.VisualStart, cm.VisualEnd, state == terminal.CopyModeVisualLine, state == terminal.CopyModeVisualBlock)
	}
	if fx.setClipboard && state.InVisual() {
		line, block := state == terminal.CopyModeVisualLine, state == terminal.CopyModeVisualBlock
		if oc.text != nil {
			fx.clipboard = oc.text(cm.VisualStart, cm.VisualEnd, line, block)
			for i := range fx.notifications {
				if strings.HasPrefix(fx.notifications[i].message, "Yanked ") {
					fx.notifications[i].message = "Yanked " + strconv.Itoa(len(fx.clipboard)) + " chars"
				}
			}
		}
		if fx.flash && oc.flash != nil {
			oc.flash(fx.flashStart, fx.flashEnd, line, fx.flashBlock)
		}
	}
	return fx.applyOver(o, oc.end)
}

func overCopyPipe(o *app.OS, oc overCopy, pipe config.CopyPipeBinding) (*app.OS, tea.Cmd) {
	cm := oc.cm
	cm.PendingCount = 0
	d := o.Settings.NotificationDuration
	if !cm.State.InVisual() {
		o.ShowNotification(fmt.Sprintf("No text is selected. Press v or V to select, then press %s.", pipe.Key), "warning", d)
		return o, nil
	}
	text := oc.selection()
	if oc.flash != nil && text != "" {
		oc.flash(cm.VisualStart, cm.VisualEnd, cm.State == terminal.CopyModeVisualLine, cm.State == terminal.CopyModeVisualBlock)
	}
	cm.State = terminal.CopyModeNormal
	if text == "" {
		return o, nil
	}
	if pipe.Cancel {
		oc.end()
	}
	o.ShowNotification(fmt.Sprintf("Running %s.", pipe.Label()), "info", d)
	return o, o.PipeYank(text, pipe.Command, pipe.Label())
}
