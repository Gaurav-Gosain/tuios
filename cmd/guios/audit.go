package main

import (
	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"
)

var (
	auditPane  func(id, mode string, t *terminal.Terminal)
	auditFrame func(a *App, c *ui.Context)
	clipSink   func(text string)
)
