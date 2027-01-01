package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/browser"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/changes"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/compare"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/files"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/hosts"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/inbox"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/look"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/navigator"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/preview"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/scrollback"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/shell"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/sidebar"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tmlview"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/transfers"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tray"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/workspaces"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/fileops"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

type appOptions struct {
	Prefs              *prefs.Prefs
	Config             *config.UserConfig
	LocalName          string
	Quit               func()
	SendNotif          func(mygo.NotificationOptions) error
	NewPreviewPage     func() (browser.Page, error)
	KeepAwakeSupported func() bool
}

type app struct {
	pr             *prefs.Prefs
	cfg            *config.UserConfig
	st             *store.Store
	hm             *hosts.Model
	forwardsPanel  *hosts.ForwardsPanel
	tools          *parityTools
	tm             *transfers.Model
	ag             *agents.Controller
	ib             *inbox.Inbox
	mode           *ui.Signal[string]
	filesScreen    *files.Screen
	reviewScreen   *changes.ReviewScreen
	previewScreen  *preview.Screen
	compareView    *compare.View
	lookPanel      *look.Panel
	lookMounted    *ui.Signal[bool]
	scrollBrowser  *scrollback.Browser
	scrollMounted  *ui.Signal[bool]
	ended          *ui.Signal[[]proto.Conversation]
	trayCtrl       *tray.Controller
	sb             *sidebar.Sidebar
	sh             *shell.Shell
	nv             *navigator.Navigator
	navMounted     *ui.Signal[bool]
	browsers       map[string]*browser.View
	panes          *term.Panes
	router         *keys.Router
	ch             *chrome
	newPreviewPage func() (browser.Page, error)

	uiCtx        *ui.Context
	opens        opener
	win          *mygo.Window
	localName    string
	notify       func(text string)
	quit         func()
	retryConnect func()

	mu               sync.Mutex
	detached         bool
	localClient      *client.Client
	remoteClients    map[string]*client.Client
	remoteDialing    map[string]bool
	previewKey       []byte
	navCaptures      map[string]*ui.Signal[string]
	tmlViews         map[string]*tmlview.View
	workingSince     map[string]time.Time
	finishedSeen     map[string]bool
	finishedKeep     []tray.Event
	keepAwakeSupport func() bool
	keepAwakeMode    string
	keepAwakeLoaded  bool
	quick            quickTerm //nolint:unused // Only macOS uses it (quick_darwin.go).
	scratchAway      *ui.Signal[bool]
	dirtyTick        *ui.Signal[int]
	dirtyByRoot      map[string]dirtyEntry
	dirtyInFlight    map[string]bool
	focusHidden      map[string][]string
	laidOut          map[string]bool
}

type dirtyEntry struct {
	count int
	at    time.Time
}

func newApp(opts appOptions) *app {
	pr := opts.Prefs
	if pr == nil {
		pr = prefs.Load()
	}
	cfg := opts.Config
	if cfg == nil {
		var err error
		cfg, err = config.LoadUserConfig()
		if err != nil {
			log.Printf("guios2: %v", err)
			cfg = config.DefaultConfig()
		}
	}
	localName := opts.LocalName
	if localName == "" {
		localName = shortMachineName()
	}
	quit := opts.Quit
	if quit == nil {
		quit = mygo.App.Quit
	}

	a := &app{
		pr:               pr,
		cfg:              cfg,
		st:               store.New(nil),
		hm:               hosts.NewModel(),
		tm:               transfers.NewModel(),
		mode:             ui.NewSignal(""),
		lookMounted:      ui.NewSignal(false),
		scrollMounted:    ui.NewSignal(false),
		navMounted:       ui.NewSignal(false),
		ended:            ui.NewSignalFunc[[]proto.Conversation](nil, func(a, b []proto.Conversation) bool { return false }),
		localName:        localName,
		keepAwakeSupport: opts.KeepAwakeSupported,
		remoteClients:    map[string]*client.Client{},
		remoteDialing:    map[string]bool{},
		navCaptures:      map[string]*ui.Signal[string]{},
		tmlViews:         map[string]*tmlview.View{},
		workingSince:     map[string]time.Time{},
		finishedSeen:     map[string]bool{},
		newPreviewPage:   opts.NewPreviewPage,
		dirtyTick:        ui.NewSignal(0),
		scratchAway:      ui.NewSignal(false),
		dirtyByRoot:      map[string]dirtyEntry{},
		dirtyInFlight:    map[string]bool{},
	}

	post := func(fn func()) {
		if a.uiCtx != nil {
			a.uiCtx.Post(fn)
			return
		}
		fn()
	}
	notify := func(text string) {
		if a.uiCtx != nil {
			a.uiCtx.Toast(text)
		}
	}
	a.notify = notify
	a.st.Post = post
	a.st.Notify = notify
	a.quit = quit
	a.tools = newParityTools()
	a.forwardsPanel = hosts.NewForwardsPanel(a.hm, post, notify)

	a.ag = agents.New(localName, post)
	a.ag.Notify = notify
	a.ag.OnNew = func() {
		if a.ch != nil {
			a.ch.spawn.Show()
		}
	}
	a.ag.OnReview = func() { a.openAgentReview(false) }
	a.ag.OnCheckpoints = func() { a.openAgentReview(true) }
	a.ag.OnChange = a.syncTrayFromAgents
	a.ag.OnBack = func() { a.openMode("") }
	a.ag.OnOpenPane = func(r agents.Row) {
		a.ag.Open.Set(false)
		a.openMode("")
		if r.Session == "" {
			return
		}
		a.mu.Lock()
		cl := a.localClient
		if r.Host != "" {
			cl = a.remoteClients[r.Host]
		}
		a.mu.Unlock()
		for _, id := range a.st.Sessions.Peek() {
			ss := a.st.Session(id)
			if ss == nil || ss.Host != r.Host || ss.Offline.Peek() {
				continue
			}
			if ss.ID == r.Session || ss.Name.Peek() == r.Session || (cl != nil && cl.SessionName(ss.ID) == r.Session) {
				a.st.Select(ss.ID)
				if r.Window != "" {
					a.st.FocusPane(ss.ID, r.Window)
				}
				return
			}
		}
	}
	a.st.ResolvePaneStatus = func(paneID string) (proto.Status, bool) {
		if p := a.st.Pane(paneID); p != nil {
			return a.ag.PaneStatus(p.Host, paneID)
		}
		return proto.Idle, false
	}

	a.trayCtrl = tray.New(tray.Options{
		Settings: pr.Settings.Peek,
		Send:     opts.SendNotif,
		OnShow:   a.showMain,
		OnOpen: func(it tray.Item) {
			a.showMain()
			if it.RowKey != "" {
				a.ag.Select(it.RowKey)
			}
			a.openMode("agents")
		},
		OnAnswer: a.answerTrayItem,
		OnQuit:   quit,
	})

	filesOpen := ui.NewMemo(func() bool { return a.mode.Get() == "files" })
	reviewOpen := ui.NewMemo(func() bool { return a.mode.Get() == "review" })
	previewOpen := ui.NewMemo(func() bool { return a.mode.Get() == "preview" })
	inboxOpen := ui.NewMemo(func() bool { return a.mode.Get() == "agents" && a.ag.Filter.Get() == "needs" })
	agentsOpen := ui.NewMemo(func() bool { return a.mode.Get() == "agents" && a.ag.Filter.Get() != "needs" })
	a.sb = sidebar.New(a.st, sidebar.Options{
		Machine: localName,
		Search:  func() { a.ch.palette.Show() },
		Inbox: func() {
			if a.mode.Peek() == "agents" && a.ag.Filter.Peek() == "needs" {
				a.openMode("")
			} else {
				a.openInbox()
			}
		},
		InboxOpen:  inboxOpen,
		InboxCount: a.ag.NeedsCount,
		Agents: func() {
			if a.mode.Peek() == "agents" && a.ag.Filter.Peek() != "needs" {
				a.openMode("")
			} else {
				a.ag.Filter.Set("all")
				a.openMode("agents")
			}
		},
		AgentsOpen: agentsOpen,
		AgentCount: ui.NewMemo(func() int { return len(a.ag.Rows.Get()) }),
		Files: func() {
			if a.mode.Peek() == "files" {
				a.openMode("")
			} else {
				a.openMode("files")
			}
		},
		FilesOpen: filesOpen,
		Review: func() {
			if a.mode.Peek() == "review" {
				a.openMode("")
			} else {
				a.openMode("review")
			}
		},
		ReviewOpen: reviewOpen,
		ReviewCount: ui.NewMemo(func() int {
			n := 0
			if a.reviewScreen != nil {
				n = a.reviewScreen.ChangedCount()
			}
			_ = a.dirtyTick.Get()
			if d := a.dirtyCountForStore(); d > n {
				n = d
			}
			return n
		}),
		Preview: func() {
			if a.mode.Peek() == "preview" {
				a.openMode("")
			} else {
				a.openMode("preview")
			}
		},
		PreviewOpen:       previewOpen,
		ShowWorkspaceMaps: true,
		PaneMenu:          a.paneMenu,
		Run:               func(id string) { a.ch.reg.Run(actions.Entry{ID: id}) },
		Settings:          func(page string) { a.ch.openSettings(page) },
		Notify:            func(text string) { a.ch.notify(text) },
		Hosts:             a.hm,
		OnCopyFile:        a.tm.CopyTo,
		OnSelectHost: func(host string) {
			if a.mode.Peek() == "files" {
				a.Files().SelectMachine(host)
				return
			}
			a.ag.OpenMachine(host)
			a.openMode("agents")
		},
		Transfers:      a.tm,
		Ended:          a.ended,
		OnResumeEnded:  a.resumeEnded,
		OnArchiveEnded: a.archiveEnded,
		AgentState: func(paneID string) (string, proto.Status, bool) {
			if p := a.st.Pane(paneID); p != nil {
				return a.ag.PaneState(p.Host, paneID)
			}
			return "", proto.Idle, false
		},
		Sections: ui.NewMemo(func() string { return pr.Settings.Get().RailSections }),
		Custom:   ui.NewMemo(func() config.SidebarCustomConfig { return pr.Settings.Get().RailCustom }),
		Dock: func() config.DockConfig {
			if pr.Settings.Get().DockCells {
				return pr.Dock.Get()
			}
			return config.DockConfig{}
		},
	})

	a.sh = shell.New(a.st, shell.Options{
		LineHeight:  func() float32 { set := pr.Settings.Get(); return set.FontSize * set.LineHeight },
		CellWidth:   func() float32 { return pr.Settings.Get().FontSize * 0.6 },
		Glance:      func(host, id string, size func() ui.Size) { a.panes.Glance(host, id, size) },
		CursorLine:  func(id string) (int, int, bool) { return a.panes.CursorLine(id) },
		Unwatch:     func() { a.panes.Unwatch() },
		PiP:         func() config.PiPConfig { return a.cfg.PiP },
		Scratch:     func(name string) store.Scratch { return actions.ScratchFor(a.cfg, name) },
		ScratchAway: a.scratchAway.Get,
		Sidebar:     a.sb.View,
		Empty:       func() { a.ch.start.Screen() },
		RetryConnect: func() {
			if a.retryConnect != nil {
				a.retryConnect()
			}
		},
		Workspaces: func(st *store.Store) { workspaces.Control(st, workspaces.Options{MovePane: st.MovePane}) },
		ModeActive: func() bool {
			return a.mode.Get() != "" || a.ag.Open.Get()
		},
		ModeTopBar: func() {
			ui.DynamicOn(a.mode.Get, func(m string) {
				switch m {
				case "files":
					a.Files().TopBar(a.st)
				case "review":
					a.Review().TopBar(a.st)
				case "preview":
					a.Preview().TopBar(a.st)
				case "compare":
					a.compareTopBar()
				default:
					a.ag.TopBar(a.st)
				}
			})
		},
		ModeView: func() {
			ui.DynamicOn(a.mode.Get, func(m string) {
				switch m {
				case "files":
					a.Files().View()
				case "review":
					a.Review().View()
				case "preview":
					a.Preview().View()
				case "compare":
					if cv := a.compareView; cv != nil {
						cv.View()
					}
				default:
					a.ag.View()
				}
			})
		},
		StageActions: true,
		PaneMenu:     a.paneMenu,
		LabelsActive: func() bool { return a.router != nil && a.router.Menu.Get() == "labels" },
	})

	a.router = keys.New(cfg, keys.Options{Send: func(id string, b []byte) { a.panes.Send(id, b) }, Notify: notify,
		Run: func(act keys.Action) { a.ch.reg.Run(actions.Entry{ID: act.Name}) }})
	keys.StoreActions(a.router, a.st)
	a.panes = term.NewPanes(client.Local{}, pr.Settings.Peek(), a.router)
	a.panes.Host = func(id string) string {
		if p := a.st.Pane(id); p != nil {
			return p.Host
		}
		return ""
	}
	a.panes.BufferSplit = a.st.BufferSplit
	a.panes.FlushSplit = a.st.FlushSplit
	a.st.Deliver = func(id string, b []byte) bool {
		if a.panes.Pane(id).State.Peek() != term.Live {
			return false
		}
		if len(b) > 0 {
			a.panes.Send(id, b)
		}
		return true
	}
	a.st.ForgetPane = a.panes.Forget
	a.panes.Gone = func(id string) bool { return a.st.Pane(id) == nil }
	a.router.Handle(func(act keys.Action) {
		sess := a.st.Active()
		if p := a.st.Pane(act.Pane); p != nil {
			sess = a.st.Session(p.Session)
		}
		if sess == nil {
			return
		}
		switch act.Name {
		case "toggle_multifocus_active":
			if id := sess.Focus.Peek(); id != "" {
				a.panes.ToggleMultifocus(sess.ID, id)
			}
		case "toggle_multifocus_all":
			a.panes.MultifocusAll(sess.ID, sess.Panes.Peek())
		default:
			a.panes.ClearMultifocus()
		}
	}, "toggle_multifocus_active", "toggle_multifocus_all", "clear_multifocus")
	a.panes.Hooks.Notify = notify
	a.panes.Hooks.Open = a.openOutputPath
	a.panes.Hooks.Hints = func() config.HintsConfig { return a.cfg.Hints }
	a.panes.Hooks.Dialect = func(id string) pastequote.Dialect {
		if p := a.st.Pane(id); p != nil {
			d := p.Data.Peek()
			return d.PasteDialect(runtime.GOOS)
		}
		return pastequote.DialectFor(runtime.GOOS, "")
	}
	a.panes.Hooks.PasteBuffer = func(id string) {
		p := a.st.Pane(id)
		if p == nil {
			return
		}
		c := ui.Current()
		a.st.PasteBuffer(p.Session, id, func(err error) {
			if err != nil {
				c.Post(func() { notify(locales.KeysNoBuffer()) })
			}
		})
	}
	a.panes.Hooks.Capture = func(id string, done func([]byte, error)) {
		p := a.st.Pane(id)
		if p == nil {
			done(nil, nil)
			return
		}
		c := ui.Current()
		a.st.Capture(p.Session, id, 200, 20000, func(raw json.RawMessage, err error) {
			c.Post(func() { done(raw, err) })
		})
	}
	a.ib = inbox.New(post)
	a.ib.Notify = notify
	a.st.Listen(a.ib.Event)
	a.st.Listen(a.onStoreTML)
	a.panes.Hooks.Inbox = a.ib
	a.panes.Hooks.Buffer = func(id, text string) {
		if p := a.st.Pane(id); p != nil {
			a.st.SetBuffer(p.Session, text)
		}
	}
	a.panes.Actions(a.router, func() string {
		if s := a.st.Active(); s != nil {
			return s.Focus.Peek()
		}
		return ""
	})
	slot.Register(slot.Terminal, a.panes.Slot)
	slot.Register(slot.TML, a.tmlSlot)
	follow := func(c *config.UserConfig) {
		rules := config.Resolve(c, config.Overrides{})
		if was := a.st.Rules; was == nil && rules.TimeMarks || was != nil && was.TimeMarks != rules.TimeMarks {
			a.panes.ShowTimeMarks(rules.TimeMarks)
		}
		a.st.Rules = &rules
	}
	follow(cfg)
	a.ch = newChrome(a.st, a.sh, pr, cfg, func(updated *config.UserConfig) { a.cfg = updated; follow(updated); a.router.Load(updated) })
	a.ch.palette.Extra = a.paletteExtras
	a.ch.palette.Facts = a.commandFacts
	a.ch.reg.Handle(func() { quit() }, "app.quit", "gui_quit", "app_quit", "app_close_window")
	a.ch.reg.Handle(func() { a.closeTopPopup() }, "popup.close")
	a.ch.reg.Handle(func() { a.openNavigator("") }, "navigator.open")
	a.ch.reg.Handle(func() { a.openScrollback() }, "scrollback.open")
	a.ch.reg.Handle(a.copyLastOutput, config.ActionCopyLastOutput)
	a.ch.reg.Handle(func() { a.loadEnded() }, "conversation.resume")
	a.ch.reg.Handle(func() {
		if a.ag.Open.Peek() {
			a.openMode("")
		} else if a.ag.NeedsCount.Peek() > 0 {
			a.openInbox()
		} else {
			a.ag.Filter.Set("all")
			a.openMode("agents")
		}
	}, "agents.toggle")
	a.ch.reg.Handle(a.openInbox, "prefix_inbox")
	a.ch.reg.Handle(func() {
		if s := a.st.Active(); s != nil {
			if row, ok := a.ag.RowForPane(s.Host, s.Focus.Peek()); ok {
				a.ag.Select(row.Key)
			}
		}
		a.openMode("agents")
		a.ag.OpenViewMode("list")
		a.ag.ActiveTab.Set("conversation")
		a.ag.FocusReply()
	}, "agent_reply")
	a.ch.reg.Handle(func() {
		a.openMode("agents")
		a.ag.OpenViewMode("mail")
	}, "open_mailbox", "prefix_mail")
	a.ch.reg.Handle(func() {
		a.openMode("agents")
		a.ag.OpenViewMode("list")
		a.ag.ActiveTab.Set("artifacts")
		if row, ok := a.ag.SelectedRow(); ok {
			a.ag.LoadArtifacts(row)
		}
	}, "agents.artifacts", "inbox_artifact")
	a.ch.reg.Handle(func() {
		if row, ok := a.ag.SelectedRow(); ok {
			a.ag.SnoozeRow(row.Key, 15*time.Minute)
		}
	}, "agent_snooze")
	a.ch.reg.Handle(func() {
		if _, ok := a.ag.SelectedRow(); ok {
			a.openMode("agents")
			a.ag.OpenViewMode("list")
			a.ag.ActiveTab.Set("conversation")
			dir := ""
			if s := a.st.Active(); s != nil {
				sd := s.Data.Peek()
				dir = sd.WorkDir()
			}
			a.ag.LoadMentionSuggestions(dir)
			a.ag.AttachOpen.Set(true)
		}
	}, "reply.mention")
	a.ch.reg.Handle(func() {
		a.openMode("agents")
		a.ag.OpenViewMode("list")
		a.ag.SubagentsOpen.Set(!a.ag.SubagentsOpen.Peek())
	}, "agent_subagents")
	a.ch.reg.Handle(func() { a.ch.openSettings("machines") }, "host.add", "add_machine")
	a.ch.reg.Handle(func() { a.ch.openSettings("appearance") }, "theme.pick", "theme_picker")
	a.ch.reg.Handle(func() { a.ch.start.OpenHelp() }, "gui_keys", "prefix_help")
	a.ch.reg.Handle(func() { a.ch.openSettings("keys") }, "prefix_keybinds")
	a.ch.reg.Handle(func() { a.ch.openSettings("") }, "prefix_settings")
	a.ch.reg.Handle(func() { a.ch.openSettings("agents") }, "prefix_agents_settings")
	a.ch.reg.Handle(func() { a.ch.palette.Show() }, "prefix_command_palette")
	a.ch.reg.Handle(func() {
		if a.mode.Peek() == "files" {
			a.openMode("")
		} else {
			a.openMode("files")
		}
	}, "files.toggle")
	a.ch.reg.Handle(func() {
		switch a.mode.Peek() {
		case "review":
			a.openMode("")
		case "agents":
			a.openAgentReview(false)
		default:
			a.openMode("review")
		}
	}, "changes.toggle", "agent_review", "prefix_review")
	a.ch.reg.Handle(func() {
		if row, ok := a.ag.SelectedRow(); ok && row.Host == "" && row.Session != "" {
			if a.st.Session(row.Session) != nil {
				a.st.Select(row.Session)
			}
		}
		a.openMode("review")
		a.Review().OpenShip()
	}, "inbox_ship")
	a.ch.reg.Handle(func() {
		atts := a.ag.Attachments.Peek()
		if len(atts) == 0 {
			if a.notify != nil {
				a.notify(locales.CockpitNoDraftImages())
			}
			return
		}
		a.openQuickLook(atts[len(atts)-1])
	}, "reply.preview")
	a.ch.reg.Handle(func() {
		if a.mode.Peek() == "preview" {
			a.openMode("")
		} else {
			a.openMode("preview")
		}
	}, "preview.toggle")
	a.ch.reg.Handle(func() {
		a.openMode("compare")
	}, "fan.compare")
	a.wirePartBActions()
	a.wireGroup3Actions()
	a.wireParityTools()
	a.wireCommands()
	a.wireReading()
	a.wireNewTask()
	a.wireTerminalCommands()
	a.wireQuickTerminal()
	routeEntries(a.ch.reg, a.router, a.st)
	a.browsers = make(map[string]*browser.View)
	slot.Register(slot.Browser, browser.Slot(browser.SlotOptions{Views: a.browsers, Window: func() *mygo.Window { return a.win }, Settings: pr.Settings}))
	return a
}

func shortMachineName() string {
	name, _ := os.Hostname()
	if i := strings.IndexByte(name, '.'); i > 0 {
		name = name[:i]
	}
	if name == "" {
		return "This machine"
	}
	return name
}

func (a *app) View() {
	a.uiCtx = ui.Current()
	ui.Watch(a.place, func(_, _ [3]string) { a.panes.EndHints() })
	a.st.SetNameSource(a.pr.Settings.Peek().SessionName)
	ui.Watch(func() string { return a.pr.Settings.Get().SessionName }, func(source, _ string) { a.st.SetNameSource(source) })
	ui.Effect(func() { a.panes.SetFont(a.pr.Settings.Get()) })
	ui.Watch(func() bool { return a.pr.Settings.Get().OptionAsAlt }, func(enabled, _ bool) {
		a.panes.SetOptionAsAlt(enabled)
	})
	ui.Watch(func() [2]string {
		l, d := a.pr.ThemeIDs()
		return [2]string{l, d}
	}, func(ids, _ [2]string) { a.panes.SetThemes(term.Themes(ids[0], ids[1])) })
	ui.Effect(func() {
		_ = a.st.Selected.Get()
		_ = a.hm.Reports.Get()
		a.postUI(func() {
			a.syncFilesMachines()
			a.syncRemoteHostStores()
		})
	})
	ui.Effect(func() {
		var roots []string
		seen := map[string]bool{}
		for _, id := range a.st.Sessions.Get() {
			ss := a.st.Session(id)
			if ss == nil {
				continue
			}
			sd := ss.Data.Get()
			if sd.Git != nil && sd.Git.Root != "" && !seen[sd.Git.Root] {
				seen[sd.Git.Root] = true
				roots = append(roots, sd.Git.Root)
			}
		}
		a.probeDirtyRoots(roots, false)
	})
	a.sh.View()
	a.popupOverlay()
	if a.forwardsPanel != nil {
		a.forwardsPanel.View()
	}
	a.parityToolsView()
	ui.Show(a.navMounted.Get, func() {
		if a.nv != nil {
			a.nv.View()
		}
	})
	ui.Show(a.scrollMounted.Get, func() {
		if a.scrollBrowser != nil {
			a.scrollBrowser.View()
		}
	})
	ui.Show(a.lookMounted.Get, func() {
		if a.lookPanel != nil {
			a.lookPanel.View()
		}
	})
	keys.Card(a.router)
	a.ch.View()
}

func (a *app) Attach(c *ui.Context, cl *client.Client, sock string) {
	a.mu.Lock()
	a.detached = false
	a.localClient = cl
	a.mu.Unlock()
	a.st.SetCommander(cl)
	if a.keepAwakeSupported() {
		a.getKeepAwake(nil)
	}
	a.st.Conn.Set(store.Conn{Phase: store.Connected})
	a.hm.OnHosts = a.st.CheckHosts
	a.hm.Attach(c, cl)
	a.tm.Attach(c, cl)
	a.ib.SetSource(cl)
	go func() { _ = cl.ActsAsPerson() }()
	a.loadEnded()
	if sock != "" {
		a.ag.AttachLocal(sock)
	}
	a.syncFilesMachines()
}

func (a *app) Detach() {
	a.mu.Lock()
	a.detached = true
	local := a.localClient
	a.localClient = nil
	remotes := a.remoteClients
	a.remoteClients = map[string]*client.Client{}
	clear(a.remoteDialing)
	clear(a.dirtyByRoot)
	clear(a.dirtyInFlight)
	a.mu.Unlock()
	if local != nil {
		_ = local.Close()
	}
	for h, rc := range remotes {
		a.st.RemoveHost(h)
		_ = rc.Close()
	}
	if a.forwardsPanel != nil {
		a.forwardsPanel.StopAll()
	}
	if a.filesScreen != nil {
		a.filesScreen.Machines.Set(nil)
	}
	a.st.SetCommander(nil)
	a.st.Apply(&proto.State{})
	if a.panes != nil {
		a.panes.Reset()
	}
	a.st.Conn.Set(store.Conn{Phase: store.Lost})
	a.hm.Detach()
	a.tm.Detach()
	a.ib.SetSource(nil)
	if a.previewScreen != nil {
		a.previewScreen.Close()
	}
	a.ag.Close()
}

func (a *app) Files() *files.Screen {
	if a.filesScreen == nil {
		a.filesScreen = files.NewScreen(files.ScreenOptions{
			OnFind:       a.findFile,
			LocalName:    a.localName,
			TabWidth:     func() int { return a.pr.Settings.Get().TabWidth },
			OnBack:       func() { a.openMode("") },
			OnOpenInPane: a.openFileInPane,
			OnInsert: func(path string) {
				s := a.st.Active()
				if s == nil {
					return
				}
				id := s.Focus.Peek()
				if id == "" {
					return
				}
				p := a.panes.Pane(id)
				if p == nil || p.Terminal() == nil {
					return
				}
				text, refusal := pastequote.Path(a.panes.Hooks.Dialect(id), path)
				if refusal != "" {
					a.notify(refusal)
					return
				}
				a.openMode("")
				p.Terminal().Paste(text)
			},
			OnSaveFile:  a.saveFile,
			OnQuickLook: a.openQuickLook,
			OnCopy: func(fromHost, srcPath, toHost string) {
				a.tm.CopyTo(fromHost, srcPath, toHost)
			},
			Post:   a.postUI,
			Notify: a.notify,
		})
	}
	return a.filesScreen
}

func (a *app) Review() *changes.ReviewScreen {
	if a.reviewScreen == nil {
		a.reviewScreen = changes.NewReviewScreen(changes.ReviewOptions{
			LoadDiff:            a.loadReviewDiff,
			OnReadIndex:         a.readReviewIndex,
			OnSendNotes:         a.sendReviewNotes,
			OnStageFile:         a.stageReviewFile,
			OnStageHunk:         a.stageReviewHunk,
			OnListCheckpoints:   a.listCheckpoints,
			OnCheckpointDiff:    a.checkpointDiff,
			OnRestoreCheckpoint: a.restoreCheckpoint,
			OnShipCommitPreview: a.previewCommit,
			OnShipCommit:        a.shipCommit,
			OnShipPushPreview:   a.shipPushPreview,
			OnShipPush:          a.shipPush,
			OnShipPRPreview:     a.shipPRPreview,
			OnShipPR:            a.shipPR,
			OnCompare:           func() { a.openMode("compare") },
			OnBack:              func() { a.openMode("") },
			Post:                a.postUI,
			Notify:              a.notify,
		})
	}
	return a.reviewScreen
}

func (a *app) Preview() *preview.Screen {
	if a.previewScreen == nil {
		a.previewScreen = preview.New(preview.Options{
			OnListServers: a.listPreviewServers,
			NewPage:       a.createPreviewPage,
			OpenGateway:   a.openPreviewGateway,
			OnFetchPage:   a.fetchPreviewPage,
			OnSendComment: a.sendPreviewComment,
			OnBack:        func() { a.openMode("") },
			Notify:        a.notify,
		})
	}
	return a.previewScreen
}

func (a *app) paletteExtras() []*palette.Item {
	var out []*palette.Item
	for _, r := range a.ag.Rows.Peek() {
		row := r
		parts := []string{}
		if row.Machine != "" {
			parts = append(parts, row.Machine)
		}
		if row.Session != "" {
			parts = append(parts, row.Session)
		}
		if row.Harness != "" {
			parts = append(parts, row.Harness)
		}
		trail := agentStatusLabel(row)
		st := proto.Idle
		trailColor := theme.Text3
		switch row.Group {
		case appui.GroupNeeds:
			st = proto.Waiting
			trailColor = theme.Need
		case appui.GroupWorking:
			st = proto.Working
			trailColor = theme.Work
		case appui.GroupDone:
			trailColor = theme.Ok
		}
		it := &palette.Item{
			Key:        "a:" + row.Key,
			Kind:       palette.KindAgent,
			Group:      "Running agents",
			Desktop:    true,
			Title:      "Agent: " + row.Name,
			Also:       strings.Join(parts, " "),
			Detail:     strings.Join(parts, " · "),
			Trail:      trail,
			TrailColor: trailColor,
			Status:     st,
		}
		it.OnRun(func() {
			a.ag.Filter.Set("all")
			a.ag.Query.Set("")
			a.ag.Select(row.Key)
			a.openMode("agents")
		})
		out = append(out, it)
	}
	for _, r := range a.hm.Reports.Peek() {
		rep := r
		status := "Connected"
		st := proto.Idle
		if rep.Status != client.HostUp {
			status = "Not reachable"
			st = proto.Failed
		}
		detail := status
		if rep.Sessions == 1 {
			detail += " · 1 session"
		} else if rep.Sessions > 1 {
			detail += fmt.Sprintf(" · %d sessions", rep.Sessions)
		}
		trail := ""
		if rep.RTTMillis > 0 && rep.Status == client.HostUp {
			trail = fmt.Sprintf("%d ms", rep.RTTMillis)
		}
		it := &palette.Item{
			Key:     "m:" + rep.Host,
			Kind:    palette.KindMachine,
			Group:   "Machines",
			Desktop: true,
			Title:   "Machine: " + rep.Host,
			Detail:  detail,
			Trail:   trail,
			Status:  st,
		}
		it.OnRun(func() {
			a.ag.OpenMachine(rep.Host)
			a.openMode("agents")
		})
		out = append(out, it)
	}
	return out
}

func (a *app) openInbox() {
	a.openMode("agents")
	a.ag.OpenViewMode("list")
	a.ag.ActiveTab.Set("conversation")
	a.ag.Query.Set("")
	a.ag.Filter.Set("needs")
	if row, ok := a.ag.SelectedRow(); ok && row.Group == appui.GroupNeeds {
		return
	}
	for _, row := range a.ag.Rows.Peek() {
		if row.Group == appui.GroupNeeds {
			a.ag.Select(row.Key)
			return
		}
	}
}

func (a *app) openAgentReview(checkpoints bool) {
	row, ok := a.ag.SelectedRow()
	if !ok || row.Session == "" || row.Window == "" {
		a.notify("The agent is unavailable. Select another agent.")
		return
	}
	a.mu.Lock()
	cl := a.localClient
	if row.Host != "" {
		cl = a.remoteClients[row.Host]
	}
	a.mu.Unlock()
	for _, id := range a.st.Sessions.Peek() {
		ss := a.st.Session(id)
		if ss == nil || ss.Host != row.Host {
			continue
		}
		data := ss.Data.Peek()
		if data.Name != row.Session && ss.ID != row.Session && (cl == nil || cl.SessionName(id) != row.Session) {
			continue
		}
		a.st.Select(id)
		a.showMode("review", &row)
		if checkpoints {
			a.Review().OpenCheckpoints()
		} else {
			a.Review().CloseCheckpoints()
		}
		return
	}
	if row.Host != "" {
		a.showMode("review", &row)
		if checkpoints {
			a.Review().OpenCheckpoints()
		} else {
			a.Review().CloseCheckpoints()
		}
		return
	}
	a.notify("The session is unavailable. Check the machine connection.")
}

func (a *app) openMode(which string) {
	a.showMode(which, nil)
}

func (a *app) showMode(which string, agent *agents.Row) {
	if a.ch != nil {
		a.ch.palette.Open.Set(false)
		a.ch.gotoP.Open.Set(false)
	}
	if which == "" {
		a.closeToolOverlays()
	}
	if which == "compare" {
		a.openCompare()
	} else {
		a.compareView = nil
	}
	a.mode.Set(which)
	a.ag.Open.Set(which == "agents")
	if a.filesScreen != nil {
		a.filesScreen.Open.Set(which == "files")
	}
	if a.reviewScreen != nil {
		a.reviewScreen.Open.Set(which == "review")
	}
	if a.previewScreen != nil {
		a.previewScreen.Open.Set(which == "preview")
	}
	if which == "files" {
		a.Files().Open.Set(true)
		a.syncFilesMachines()
	}
	if which == "review" {
		a.Review().Open.Set(true)
		a.loadReviewForSelectedSession(agent)
	}
	if which == "preview" {
		a.Preview().Open.Set(true)
		a.loadPreviewForSelectedSession()
	}
	if which == "" {
		a.postUI(func() {
			if ss := a.st.Active(); ss != nil {
				if p := a.panes.Pane(ss.Focus.Peek()); p != nil {
					p.Focus()
				}
			}
		})
	}
}

func (a *app) syncFilesMachines() {
	if a.filesScreen == nil {
		return
	}
	a.mu.Lock()
	cl := a.localClient
	a.mu.Unlock()
	var list []files.MachineSource
	if cl != nil {
		root := ""
		hasGit := false
		if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
			sd := ss.Data.Peek()
			root = sd.WorkDir()
			hasGit = sd.Git != nil && sd.Git.Branch != ""
		}
		if root == "" {
			root, _ = os.Getwd()
		}
		list = append(list, files.MachineSource{
			Host:        "",
			Label:       a.localName,
			Root:        root,
			DisplayRoot: proto.ShortDir(root),
			FS:          cl,
			Git:         hasGit,
		})
	}
	for _, rep := range a.hm.Reports.Peek() {
		if rep.Host == "" || rep.Status != client.HostUp {
			continue
		}
		host := rep.Host
		list = append(list, files.MachineSource{
			Host:        host,
			Label:       host,
			Root:        "~",
			DisplayRoot: host + ":~",
			FS:          &remoteDaemonFS{remote: func() *dc.Remote { return a.ag.Remote(host) }},
		})
	}
	if len(list) > 0 {
		a.filesScreen.Machines.Set(list)
	}
}

func (a *app) openForwards() {
	if a.forwardsPanel != nil {
		a.forwardsPanel.Show()
	}
}

func (a *app) syncRemoteHostStores() {
	if a.hm == nil {
		return
	}
	upHosts := map[string]bool{}
	for _, rep := range a.hm.Reports.Peek() {
		if rep.Host != "" && rep.Status == client.HostUp {
			upHosts[rep.Host] = true
		}
	}
	var drop []*client.Client
	var dropNames []string
	var needDial []string
	a.mu.Lock()
	for h, rc := range a.remoteClients {
		if !upHosts[h] {
			drop = append(drop, rc)
			dropNames = append(dropNames, h)
			delete(a.remoteClients, h)
		}
	}
	for h := range upHosts {
		if a.remoteClients[h] == nil && !a.remoteDialing[h] {
			a.remoteDialing[h] = true
			needDial = append(needDial, h)
		}
	}
	a.mu.Unlock()
	for _, rc := range drop {
		_ = rc.Close()
	}
	for _, h := range dropNames {
		a.panes.ForgetHost(h)
		a.st.RemoveHost(h)
	}
	for _, host := range needDial {
		h := host
		go func() {
			rc, err := client.ConnectHost(h)
			a.mu.Lock()
			delete(a.remoteDialing, h)
			if err != nil {
				a.mu.Unlock()
				return
			}
			if a.localClient == nil {
				a.mu.Unlock()
				_ = rc.Close()
				return
			}
			a.remoteClients[h] = rc
			ctx := a.uiCtx
			a.mu.Unlock()
			rc.OnEvent(func(m proto.Message) {
				if m.Event == "state" && m.State != nil {
					apply := func() {
						a.mu.Lock()
						current := a.remoteClients[h] == rc
						a.mu.Unlock()
						if current {
							a.st.ApplyHost(h, m.State)
						}
					}
					if ctx != nil {
						ctx.Post(apply)
					} else {
						apply()
					}
				}
			})
			reg := func() {
				a.mu.Lock()
				current := a.remoteClients[h] == rc
				a.mu.Unlock()
				if current {
					a.st.SetHostCommander(h, rc)
				}
			}
			if ctx != nil {
				ctx.Post(reg)
			} else {
				reg()
			}
			rc.Go("subscribe", nil, nil)
		}()
	}
}

func (a *app) openFileInPane(host, filePath string) error { return a.openFileAt(host, filePath, 0) }

func (a *app) openFileAt(host, filePath string, line int) error {
	if filePath == "" {
		return errors.New("no file is selected")
	}
	editorCfg := ""
	if a.cfg != nil {
		editorCfg = a.cfg.Appearance.Sidebar.Editor
	}
	argv, err := fileops.EditorArgv(editorCfg)
	if err != nil {
		return err
	}
	return a.runInWindow(host, path.Base(strings.ReplaceAll(filePath, "\\", "/")), fileops.EditorCommand(argv, filePath, line))
}

func (a *app) runInWindow(host, name string, command []string) error {
	sessName := a.selectedSessionName()

	params := map[string]any{
		"name":    name,
		"command": command,
		"focus":   true,
	}
	if sessName != "" {
		params["session"] = sessName
	}

	if host != "" {
		if r := a.ag.Remote(""); r != nil && sessName != "" {
			params["host"] = host
			return r.Call("new-window", params, nil)
		}
		if r := a.ag.Remote(host); r != nil {
			delete(params, "session")
			return r.Call("new-window", params, nil)
		}
		return fmt.Errorf("machine %s is not connected", host)
	}

	if r := a.ag.Remote(""); r != nil {
		return r.Call("new-window", params, nil)
	}
	a.mu.Lock()
	cl := a.localClient
	a.mu.Unlock()
	if cl == nil {
		return errNoDaemon
	}
	return cl.Call("verb", proto.VerbParams{
		Verb:    "new-window",
		Session: a.st.Selected.Peek(),
		Args:    params,
	}, nil)
}

func (a *app) selectedSessionName() string {
	sid := a.st.Selected.Peek()
	if sid == "" {
		return ""
	}
	a.mu.Lock()
	cl := a.localClient
	if ss := a.st.Session(sid); ss != nil && ss.Host != "" {
		cl = a.remoteClients[ss.Host]
	}
	a.mu.Unlock()
	if cl != nil {
		if n := cl.SessionName(sid); n != "" {
			return n
		}
	}
	if ss := a.st.Session(sid); ss != nil {
		return ss.Name.Peek()
	}
	return ""
}

func (a *app) loadReviewForSelectedSession(agent *agents.Row) {
	rs := a.Review()
	ss := a.st.Active()
	if ss == nil && agent == nil {
		rs.Branch.Set("")
		rs.AgentTarget.Set("")
		rs.AgentName.Set("")
		rs.AgentStatus.Set("")
		rs.Diff.Set(nil)
		return
	}
	var sessName, winID, host, branch, dir string
	if ss != nil && (agent == nil || ss.Host == agent.Host) {
		sd := ss.Data.Peek()
		sessName = a.selectedSessionName()
		winID = ss.Focus.Peek()
		host = ss.Host
		dir = sd.WorkDir()
		if sd.Git != nil {
			branch = sd.Git.Branch
		}
	}
	if agent != nil {
		host, sessName, winID = agent.Host, agent.Session, agent.Window
	} else if p := a.st.Pane(winID); p != nil && p.Data.Peek().Host != "" {
		host = p.Data.Peek().Host
	}
	rs.Branch.Set(branch)
	if agent == nil {
		if row, ok := a.ag.RowForPane(host, winID); ok && row.Session == sessName {
			agent = &row
		} else if row, ok := a.ag.FindAgentForSession(host, sessName); ok {
			agent = &row
		}
	}
	if agent != nil {
		rs.AgentTarget.Set(agent.Key)
		rs.AgentName.Set(agent.Name)
		rs.AgentStatus.Set(agentStatusLabel(*agent))
	} else {
		rs.AgentTarget.Set("")
		rs.AgentName.Set("")
		rs.AgentStatus.Set("")
	}
	rs.LoadTarget(changes.LoadRequest{
		Host:    host,
		Session: sessName,
		Window:  winID,
		Dir:     dir,
		Base:    rs.BaseName.Peek(),
		Context: rs.ContextLines.Peek(),
	})
}

func agentStatusLabel(r agents.Row) string {
	switch r.Group {
	case appui.GroupNeeds:
		return "Needs you"
	case appui.GroupWorking:
		return "Working"
	case appui.GroupDone:
		return "Ready"
	default:
		return ""
	}
}

func (a *app) loadReviewDiff(ctx context.Context, req changes.LoadRequest) (*review.Diff, error) {
	ctxLines := req.Context
	if ctxLines <= 0 {
		ctxLines = changes.DefaultContextLines
	}
	r := a.ag.Remote(req.Host)
	if req.Host != "" && r == nil {
		return nil, fmt.Errorf("machine %s is not connected", req.Host)
	}
	if r != nil {
		params := map[string]any{"context": ctxLines}
		if req.Base != "" {
			params["base"] = req.Base
		}
		if req.Session != "" {
			params["session"] = req.Session
			if req.Window != "" {
				params["window"] = req.Window
			}
		} else if req.Dir != "" && req.Host == "" {
			params["dir"] = req.Dir
		}
		var out struct {
			Base        string        `json:"base"`
			BaseSHA     string        `json:"base_sha"`
			Uncommitted bool          `json:"uncommitted"`
			TreeSHA     string        `json:"tree_sha"`
			Files       []review.File `json:"files"`
			Totals      review.Totals `json:"totals"`
			Truncated   bool          `json:"truncated"`
		}
		if err := r.Call("review-diff", params, &out); err != nil {
			return nil, err
		}
		diff := &review.Diff{
			Base:        out.Base,
			BaseSHA:     out.BaseSHA,
			Uncommitted: out.Uncommitted,
			TreeSHA:     out.TreeSHA,
			Files:       out.Files,
			Totals:      out.Totals,
			Truncated:   out.Truncated,
		}
		if req.Host == "" {
			a.syncDirtyFromDiff(req.Dir, req.Session, len(diff.Files))
		}
		return diff, nil
	}
	if req.Dir == "" {
		return nil, errNoDaemon
	}
	resolved, err := review.ResolveBase(ctx, req.Dir, req.Base, "", req.Base == "" || req.Base == "HEAD")
	if err != nil {
		return nil, err
	}
	diff, err := review.Build(ctx, review.Options{
		Dir:     req.Dir,
		Base:    resolved,
		Context: ctxLines,
		Limits:  review.DefaultLimits,
	})
	if err == nil && req.Host == "" {
		a.syncDirtyFromDiff(req.Dir, req.Session, len(diff.Files))
	}
	return diff, err
}

func (a *app) syncDirtyFromDiff(dir, sessName string, count int) {
	root := ""
	if dir != "" {
		if _, _, r, ok := gitstate.Locate(dir); ok {
			root = r
		}
	}
	if root == "" && sessName != "" {
		for _, id := range a.st.Sessions.Peek() {
			ss := a.st.Session(id)
			if ss == nil {
				continue
			}
			sd := ss.Data.Peek()
			if (ss.Name.Peek() == sessName || ss.ID == sessName) && sd.Git != nil && sd.Git.Root != "" {
				root = sd.Git.Root
				break
			}
		}
	}
	if root == "" {
		return
	}
	a.mu.Lock()
	a.dirtyByRoot[root] = dirtyEntry{count: count, at: time.Now()}
	a.mu.Unlock()
	a.postUI(func() { a.dirtyTick.Set(a.dirtyTick.Peek() + 1) })
}

func (a *app) dirtyCountForStore() int {
	var roots []string
	seen := map[string]bool{}
	for _, id := range a.st.Sessions.Get() {
		ss := a.st.Session(id)
		if ss == nil {
			continue
		}
		sd := ss.Data.Get()
		if sd.Git == nil || sd.Git.Root == "" || seen[sd.Git.Root] {
			continue
		}
		seen[sd.Git.Root] = true
		roots = append(roots, sd.Git.Root)
	}
	if len(roots) == 0 {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	total := 0
	for _, root := range roots {
		if e, ok := a.dirtyByRoot[root]; ok {
			total += e.count
		}
	}
	return total
}

func (a *app) probeDirtyRoots(roots []string, force bool) {
	if len(roots) == 0 {
		return
	}
	now := time.Now()
	var todo []string
	a.mu.Lock()
	if a.detached {
		a.mu.Unlock()
		return
	}
	for _, root := range roots {
		if root == "" || a.dirtyInFlight[root] {
			continue
		}
		if e, ok := a.dirtyByRoot[root]; ok && !force && now.Sub(e.at) < 3*time.Second {
			continue
		}
		a.dirtyInFlight[root] = true
		todo = append(todo, root)
	}
	a.mu.Unlock()
	if len(todo) == 0 {
		return
	}
	go func() {
		changed := false
		for _, root := range todo {
			d, ok := gitstate.ReadDirty(root)
			count := 0
			if ok {
				count = d.Staged + d.Modified + d.Untracked
			}
			a.mu.Lock()
			delete(a.dirtyInFlight, root)
			if !a.detached {
				prev, had := a.dirtyByRoot[root]
				a.dirtyByRoot[root] = dirtyEntry{count: count, at: time.Now()}
				if !had || prev.count != count {
					changed = true
				}
			}
			a.mu.Unlock()
		}
		if changed {
			a.postUI(func() { a.dirtyTick.Set(a.dirtyTick.Peek() + 1) })
		}
	}()
}

func (a *app) sendReviewNotes(agentTarget, msg string, _ []review.Note) error {
	key := agentTarget
	if key == "" {
		rs := a.Review()
		host := rs.Host.Peek()
		sess := rs.Session.Peek()
		if sess == "" {
			sess = a.selectedSessionName()
		}
		if row, ok := a.ag.FindAgentForSession(host, sess); ok {
			key = row.Key
		}
	}
	if key == "" {
		return errText("No agent is running in this session. Your notes were kept.")
	}
	return a.ag.SendMessageTo(key, msg)
}

func (a *app) stageReviewFile(host, sess, win, filePath string, unstage bool) error {
	r := a.ag.Remote(host)
	if r == nil {
		return errNoDaemon
	}
	action := "stage"
	if unstage {
		action = "unstage"
	}
	params := map[string]any{
		"action": action,
		"path":   filePath,
	}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	return r.CallHuman("review-stage", params, nil)
}

func (a *app) stageReviewHunk(host, sess, win, filePath, hunkHeader string, contextLines int, unstage bool) error {
	r := a.ag.Remote(host)
	if r == nil {
		return errNoDaemon
	}
	action := "stage"
	if unstage {
		action = "unstage"
	}
	if contextLines <= 0 {
		contextLines = changes.DefaultContextLines
	}
	params := map[string]any{
		"action":  action,
		"path":    filePath,
		"hunk":    hunkHeader,
		"context": contextLines,
	}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	return r.CallHuman("review-stage", params, nil)
}

func (a *app) syncTrayFromAgents() {
	rows := a.ag.Rows.Peek()
	now := time.Now()
	a.mu.Lock()
	var events []tray.Event
	for _, r := range rows {
		if r.Group == appui.GroupWorking {
			if _, ok := a.workingSince[r.Key]; !ok {
				start := now
				if r.StateAt > 0 {
					var parsed time.Time
					switch {
					case r.StateAt < 1e12:
						parsed = time.Unix(r.StateAt, 0)
					case r.StateAt < 1e15:
						parsed = time.UnixMilli(r.StateAt)
					default:
						parsed = time.Unix(0, r.StateAt)
					}
					if parsed.Year() >= 2020 {
						start = parsed
					}
				}
				a.workingSince[r.Key] = start
			}
		} else if start, wasWorking := a.workingSince[r.Key]; wasWorking {
			delete(a.workingSince, r.Key)
			dur := now.Sub(start)
			if r.Group != appui.GroupNeeds && dur >= tray.DefaultLongTaskThreshold {
				evID := fmt.Sprintf("done:%s:%d", r.Key, r.StateAt)
				if !a.finishedSeen[evID] {
					a.finishedSeen[evID] = true
					ev := tray.Event{
						ID:       evID,
						RowKey:   r.Key,
						Kind:     tray.EventTaskEnded,
						Host:     r.Host,
						Session:  r.Session,
						Window:   r.Window,
						Agent:    r.Name,
						Title:    r.Name,
						Body:     r.Preview,
						Duration: dur,
						Failed:   r.State == dc.AgentErrored,
					}
					a.finishedKeep = append([]tray.Event{ev}, a.finishedKeep...)
					if len(a.finishedKeep) > 10 {
						a.finishedKeep = a.finishedKeep[:10]
					}
				}
			}
		}
		if r.Group == appui.GroupNeeds {
			isApproval := r.Item != nil && (r.Item.Kind == dc.AttentionApproval || r.Item.Kind == dc.AttentionPlan)
			id := "needs:" + r.Key
			if r.Item != nil && r.Item.ID != "" {
				id += ":" + r.Item.ID
			}
			body := r.Preview
			if r.Item != nil && strings.TrimSpace(r.Item.Summary) != "" {
				body = strings.TrimSpace(r.Item.Summary)
			}
			events = append(events, tray.Event{
				ID:         id,
				RowKey:     r.Key,
				QuestionID: agents.QuestionID(r),
				Kind:       tray.EventNeedsYou,
				Host:       r.Host,
				Session:    r.Session,
				Window:     r.Window,
				Agent:      r.Name,
				Title:      r.Name,
				Body:       body,
				IsApproval: isApproval,
				Options:    tray.OptionsFromAgent(agents.QuestionOptions(r), isApproval),
			})
		}
	}
	finished := append([]tray.Event(nil), a.finishedKeep...)
	a.mu.Unlock()

	for _, ev := range events {
		a.trayCtrl.Notifier.Handle(ev)
	}
	for _, ev := range finished {
		a.trayCtrl.Notifier.Handle(ev)
	}
	events = append(events, finished...)
	a.trayCtrl.SetItems(events)
}

func (a *app) answerTrayItem(it tray.Item, choice string, idx int) error {
	if it.RowKey == "" {
		return errors.New("no agent is attached to this item")
	}
	ch := make(chan error, 1)
	a.ag.AnswerRowWithID(it.RowKey, it.QuestionID, choice, idx, func(err error) { ch <- err })
	return <-ch
}

type remoteDaemonFS struct {
	remote func() *dc.Remote
}

func (f *remoteDaemonFS) Call(method string, params, out any) error {
	r := f.remote()
	if r == nil {
		return errors.New("remote machine is not connected")
	}
	switch method {
	case "fs.list":
		var p proto.FSListParams
		if err := remarshal(params, &p); err != nil {
			return err
		}
		dir := p.Dir
		if dir == "" {
			dir = "~"
		}
		var res struct {
			Dir     string `json:"dir"`
			Parent  string `json:"parent"`
			Home    string `json:"home"`
			Entries []struct {
				Name     string `json:"name"`
				Kind     string `json:"kind"`
				LinkKind string `json:"link_kind"`
			} `json:"entries"`
		}
		if err := r.Call("file-list", map[string]any{"dir": dir, "hidden": p.Hidden, "limit": 500}, &res); err != nil {
			return err
		}
		list := proto.FSList{Dir: res.Dir, Parent: res.Parent, Home: res.Home, Entries: make([]proto.FSEntry, 0, len(res.Entries))}
		for _, e := range res.Entries {
			list.Entries = append(list.Entries, proto.FSEntry{Name: e.Name, Dir: e.Kind == "dir" || (e.Kind == "symlink" && e.LinkKind == "dir")})
		}
		return remarshal(list, out)
	case "fs.stat":
		var p proto.FSStatParams
		if err := remarshal(params, &p); err != nil {
			return err
		}
		var res struct {
			Path   string `json:"path"`
			Exists bool   `json:"exists"`
			Size   int64  `json:"size"`
			Info   struct {
				Kind     string `json:"kind"`
				LinkKind string `json:"link_kind"`
			} `json:"info"`
		}
		if err := r.Call("file-stat", map[string]any{"path": p.Path}, &res); err != nil {
			return err
		}
		st := proto.FSStat{
			Path:   res.Path,
			Exists: res.Exists,
			Dir:    res.Info.Kind == "dir" || (res.Info.Kind == "symlink" && res.Info.LinkKind == "dir"),
			Size:   res.Size,
		}
		return remarshal(st, out)
	case "fs.read":
		var p proto.FSReadParams
		if err := remarshal(params, &p); err != nil {
			return err
		}
		args := map[string]any{"path": p.Path}
		if p.Max > 0 {
			args["length"] = p.Max
		}
		var res struct {
			Content string `json:"content"`
		}
		if err := r.Call("file-read", args, &res); err != nil {
			return err
		}
		b, err := base64.StdEncoding.DecodeString(res.Content)
		if err != nil {
			return err
		}
		return remarshal(proto.FSRead{Data: b}, out)
	default:
		return fmt.Errorf("remote files do not support %s", method)
	}
}

func remarshal(in, out any) error {
	if out == nil {
		return nil
	}
	b, err := jsonx.Marshal(in)
	if err != nil {
		return err
	}
	return jsonx.Unmarshal(b, out)
}
