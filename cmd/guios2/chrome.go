package main

import (
	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

type chrome struct {
	reg     *actions.Registry
	asker   *dialog.Asker
	palette *palette.Palette
	shell   *actions.Handlers
	cfg     *config.UserConfig
	ctx     *ui.Context
}

func newChrome(st *store.Store, sh *shell.Shell, pr *prefs.Prefs, cfg *config.UserConfig) *chrome {
	c := &chrome{reg: actions.NewRegistry(), asker: dialog.NewAsker(), cfg: cfg}
	conf := func() *config.UserConfig { return c.cfg }
	c.palette = palette.New(st, c.reg, conf)
	c.reg.Missing = func(e actions.Entry) { c.notify(e.Title + " is not available in guios2 yet.") }
	c.shell = actions.NewHandlers(c.reg, actions.Deps{
		Store: st, Ask: c.asker.Ask, Notify: c.notify, Sidebar: sh.SidebarShown, Settings: pr.Settings,
		Config: conf,
		Reload: func() {
			if cfg, err := config.LoadUserConfig(); err == nil {
				c.cfg = cfg
			}
		},
		Palette: c.palette.Show, Quit: mygo.App.Quit, RestartDaemon: cli.RestartDaemon,
		Post: func(fn func()) { c.ctx.Post(fn) },
	})
	return c
}

func (c *chrome) notify(text string) {
	if c.ctx != nil {
		c.ctx.Toast(text)
	}
}

func (c *chrome) View() {
	c.ctx = ui.Current()
	c.shell.View()
	c.palette.View()
	c.asker.View()
	dialog.Toasts()
}
