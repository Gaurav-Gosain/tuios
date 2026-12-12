package main

import (
	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	setwin "github.com/Gaurav-Gosain/tuios/cmd/guios2/settings"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/spawn"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/start"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

type chrome struct {
	reg     *actions.Registry
	asker   *dialog.Asker
	palette *palette.Palette
	gotoP   *palette.Palette
	spawn   *spawn.Sheet
	prefs   *setwin.Window
	start   *start.Start
	shell   *actions.Handlers
	cfg     *config.UserConfig
	ctx     *ui.Context
}

func newChrome(st *store.Store, sh *shell.Shell, pr *prefs.Prefs, cfg *config.UserConfig) *chrome {
	c := &chrome{reg: actions.NewRegistry(), asker: dialog.NewAsker(), cfg: cfg}
	conf := func() *config.UserConfig { return c.cfg }
	c.palette = palette.New(st, c.reg, conf)
	c.spawn = spawn.New(spawn.Deps{Store: st, Notify: c.notify, Post: func(fn func()) { c.ctx.Post(fn) }})
	c.prefs = setwin.New(setwin.Deps{
		Settings: pr.Settings, TuiosTheme: pr.TuiosTheme.Peek, Notify: c.notify, RestartDaemon: cli.RestartDaemon,
		Reload: func() {
			if cfg, err := config.LoadUserConfig(); err == nil {
				c.cfg = cfg
			}
		},
	})
	c.start = start.New(start.Deps{Reg: c.reg, Config: conf})
	c.reg.Handle(c.start.StartTour, "learn.tour")
	c.reg.Handle(c.start.OpenHelp, "help.keys", "help")
	c.reg.Missing = func(e actions.Entry) { c.notify(e.Title + " is not available in guios2 yet.") }
	c.shell = actions.NewHandlers(c.reg, actions.Deps{
		Store: st, Ask: c.asker.Ask, Notify: c.notify, Sidebar: sh.SidebarShown, Settings: pr.Settings,
		Config: conf,
		Reload: func() {
			if cfg, err := config.LoadUserConfig(); err == nil {
				c.cfg = cfg
			}
		},
		Palette: c.palette.Show, Goto: func(q string) { c.gotoP.ShowWith(q) }, NewAgent: c.spawn.Show, OpenSettings: c.prefs.Open, Quit: mygo.App.Quit, RestartDaemon: cli.RestartDaemon,
		Post: func(fn func()) { c.ctx.Post(fn) },
	})
	c.gotoP = palette.NewGoto(st, conf, palette.GotoDeps{
		RenameSession: c.shell.RenameSession, RenameWorkspace: c.shell.RenameWorkspace, NewSession: c.shell.NewSession,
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
	c.gotoP.View()
	c.spawn.View()
	c.start.TourView()
	c.start.HelpView()
	c.asker.View()
	dialog.Toasts()
}
