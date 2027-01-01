package main

import (
	"errors"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/celebrate"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/locate"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/newtask"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/plugins"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/reader"
	setwin "github.com/Gaurav-Gosain/tuios/cmd/guios2/settings"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/spawn"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/start"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/usage"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

type chrome struct {
	reg     *actions.Registry
	asker   *dialog.Asker
	palette *palette.Palette
	gotoP   *palette.Palette
	spawn   *spawn.Sheet
	newTask *newtask.Sheet
	reader  *reader.Panel
	locate  *locate.Panel
	prefs   *setwin.Window
	pr      *prefs.Prefs
	start   *start.Start
	party   *celebrate.Party
	plugins *plugins.Approvals
	usage   *usage.Usage
	shell   *actions.Handlers
	cfg     *config.UserConfig
	ctx     *ui.Context
	reload  func()

	refreshMenu        func()
	refreshQuick       func()
	keepAwakeSupported func() bool
	keepAwakeMode      func() string
	setKeepAwake       func(string)
}

func newChrome(st *store.Store, sh *shell.Shell, pr *prefs.Prefs, cfg *config.UserConfig, apply func(*config.UserConfig)) *chrome {
	c := &chrome{reg: actions.NewRegistry(), asker: dialog.NewAsker(), pr: pr, cfg: cfg}
	c.reload = func() {
		if updated, err := config.LoadUserConfig(); err == nil {
			c.cfg = updated
			apply(updated)
			if c.refreshMenu != nil {
				c.refreshMenu()
			}
			if c.refreshQuick != nil {
				c.refreshQuick()
			}
		}
	}
	conf := func() *config.UserConfig { return c.cfg }
	c.palette = palette.New(st, c.reg, conf)
	c.spawn = spawn.New(spawn.Deps{Store: st, Notify: c.notify, Post: func(fn func()) { c.ctx.Post(fn) }})
	c.reader = reader.New()
	c.start = start.New(start.Deps{Reg: c.reg, Config: conf})
	c.reg.Handle(c.start.StartTour, "learn.tour")
	c.reg.Handle(c.start.OpenHelp, "help.keys", "help")
	post := func(fn func()) { c.ctx.Post(fn) }
	c.party = celebrate.New()
	c.reg.Handle(func() { c.party.Start(true) }, "view.celebrate", "gui_celebrate")
	c.plugins = plugins.New(plugins.Deps{Store: st, Notify: c.notify, Post: post})
	c.usage = usage.New(usage.Deps{Store: st, Post: post, Read: func(out *usage.Reply) error {
		v, ok := st.Commander().(interface {
			VerbInto(name string, params map[string]any, human bool, out any) error
		})
		if !ok {
			return errNoDaemon
		}
		return v.VerbInto("pane-usage", nil, false, out)
	}})
	c.reg.Handle(c.usage.Toggle, "usage.toggle")
	c.reg.Missing = func(e actions.Entry) { c.notify(e.Title + " is not available here.") }
	c.shell = actions.NewHandlers(c.reg, actions.Deps{
		Store: st, Ask: c.asker.Ask, Notify: c.notify, Sidebar: sh.SidebarShown, Settings: pr.Settings,
		Config:  conf,
		Reload:  c.reload,
		Palette: c.palette.Show, Goto: func(q string) { c.gotoP.ShowWith(q) }, NewAgent: c.spawn.Show, OpenSettings: c.openSettings, Quit: mygo.App.Quit, RestartDaemon: cli.RestartDaemon,
		Post: func(fn func()) { c.ctx.Post(fn) },
		SetPaneAccent: func(paneID, accent string) {
			st.SetPaneAccent(paneID, accent)
			if accent == "" {
				c.notify("Cleared pane accent.")
			} else {
				c.notify("Pane accent set to " + accent + ".")
			}
		},
	})
	c.gotoP = palette.NewGoto(st, conf, palette.GotoDeps{
		RenameSession: c.shell.RenameSession, RenameWorkspace: c.shell.RenameWorkspace, NewSession: c.shell.NewSession,
	})
	return c
}

var errNoDaemon = errors.New("the tuios daemon is not connected")

func (c *chrome) openSettings(page string) {
	if c.prefs == nil {
		c.prefs = setwin.New(setwin.Deps{
			Settings: c.pr.Settings, TuiosTheme: c.pr.TuiosTheme.Peek, Notify: c.notify, RestartDaemon: cli.RestartDaemon,
			KeepAwakeSupported: c.keepAwakeSupported,
			KeepAwakeMode:      c.keepAwakeMode,
			SetKeepAwake:       c.setKeepAwake,
			Reload:             c.reload,
		})
	}
	c.prefs.Open(page)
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
	c.newTask.View()
	c.reader.View()
	c.locate.View()
	c.start.TourView()
	c.start.HelpView()
	c.usage.View()
	c.plugins.View()
	c.party.View()
	c.asker.View()
	dialog.Toasts()
}
