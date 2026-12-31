package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/transfers"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

type parityTools struct {
	sheet        *ui.Signal[string]
	rightSidebar *ui.Signal[bool]
	showKeys     *ui.Signal[bool]
	keysPressed  *ui.Signal[string]
	calm         *ui.Signal[bool]
	pip          *ui.Signal[bool]
	screensaver  *ui.Signal[bool]
	noteDraft    *ui.Signal[string]
	scrollDraft  *ui.Signal[string]
	pathItems    *ui.Signal[[]string]
	noteSession  string
}

func newParityTools() *parityTools {
	return &parityTools{
		sheet:        ui.NewSignal(""),
		rightSidebar: ui.NewSignal(false),
		showKeys:     ui.NewSignal(false),
		keysPressed:  ui.NewSignal(""),
		calm:         ui.NewSignal(false),
		pip:          ui.NewSignal(false),
		screensaver:  ui.NewSignal(false),
		noteDraft:    ui.NewSignal(""),
		scrollDraft:  ui.NewSignal(""),
		pathItems:    ui.NewSignalFunc[[]string](nil, func(_, _ []string) bool { return false }),
	}
}

func (a *app) closeToolOverlays() {
	if a.tools == nil {
		return
	}
	a.tools.sheet.Set("")
	a.tools.rightSidebar.Set(false)
	a.tools.showKeys.Set(false)
	a.tools.keysPressed.Set("")
	a.tools.calm.Set(false)
	a.tools.pip.Set(false)
	a.tools.screensaver.Set(false)
	if a.forwardsPanel != nil {
		a.forwardsPanel.Close()
	}
}

func (a *app) wireParityTools() {
	if a.tools == nil {
		a.tools = newParityTools()
	}
	a.ch.reg.Handle(func() { a.openConversationsPalette() }, "conversation.resume")
	a.ch.reg.Handle(func() { a.toggleScratchPane() }, "toggle_scratch")
	a.ch.reg.Handle(func() { a.confirmQuitAll() }, "app.quitAll", "gui_quit_all")
	a.ch.reg.Handle(func() { a.openToolSheet("transfers") }, "prefix_transfers")
	a.ch.reg.Handle(func() { a.openToolSheet("cli") }, "cli.install", "gui_install_cli")
	a.ch.reg.Handle(func() { a.openToolSheet("tutor") }, "learn.tutor")
	a.ch.reg.Handle(func() { a.tools.rightSidebar.Set(!a.tools.rightSidebar.Peek()) }, "rightSidebar.toggle", "prefix_toggle_other_rail")
	a.ch.reg.Handle(func() { a.openToolSheet("theme") }, "edit_theme", "theme.edit")
	a.ch.reg.Handle(func() { a.openScrollbackEditor() }, "edit_scrollback")
	a.ch.reg.Handle(func() { a.openToolSheet("look") }, "look_picker")
	a.ch.reg.Handle(func() { a.openToolSheet("presets") }, "open_keybind_presets")
	a.ch.reg.Handle(func() { a.openPathPicker() }, "pick_path")
	a.ch.reg.Handle(func() { a.toggleToolSheet("debug") }, "prefix_debug", "toggle_logs", "debug_prefix_logs", "toggle_cache_stats", "debug_prefix_cache")
	a.router.Pressed = func(key string) {
		if !a.tools.showKeys.Peek() {
			return
		}
		shown := append(strings.Fields(a.tools.keysPressed.Peek()), actions.ChordFor(key, ""))
		a.tools.keysPressed.Set(strings.Join(shown[max(len(shown)-6, 0):], "  "))
	}
	a.ch.reg.Handle(func() {
		a.tools.keysPressed.Set("")
		a.tools.showKeys.Set(!a.tools.showKeys.Peek())
	}, "debug_prefix_showkeys")
	a.ch.reg.Handle(func() { a.openToolSheet("tapes") }, "prefix_tape", "toggle_tape_manager", "tape_prefix_review")
	a.ch.reg.Handle(func() { a.openSessionNote() }, "set_note")
	a.ch.reg.Handle(func() { a.tools.screensaver.Set(!a.tools.screensaver.Peek()) }, "start_screensaver")
	a.ch.reg.Handle(func() {
		next := !a.tools.calm.Peek()
		a.tools.calm.Set(next)
		if a.sh != nil {
			a.sh.SidebarShown.Set(!next)
		}
	}, "toggle_calm")
	a.ch.reg.Handle(func() { a.tools.pip.Set(!a.tools.pip.Peek()) }, "toggle_pip")
	a.ch.reg.Handle(func() {
		focus := ""
		if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
			focus = ss.Focus.Peek()
		}
		a.router.Do("toggle_multifocus_active", focus)
	}, "toggle_multifocus_active")
	a.ch.reg.Handle(func() {
		focus := ""
		if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
			focus = ss.Focus.Peek()
		}
		a.router.Do("gui_copy_mode", focus)
	}, "gui_copy_mode")
	a.ch.reg.Handle(func() {
		if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
			if p := a.panes.Pane(ss.Focus.Peek()); p != nil && p.Terminal() != nil {
				if sel := p.Terminal().Selection().Text; sel != "" && a.uiCtx != nil {
					a.uiCtx.WriteClipboard(sel)
				}
			}
		}
	}, "gui_copy")
	a.ch.reg.Handle(func() { a.pasteClipboardToFocused() }, "gui_paste")
}

func (a *app) pasteClipboardToFocused() {
	ss := a.st.Session(a.st.Selected.Peek())
	if ss == nil || a.uiCtx == nil {
		return
	}
	if p := a.panes.Pane(ss.Focus.Peek()); p != nil && p.Terminal() != nil {
		if text := a.uiCtx.Clipboard().Text(); text != "" {
			p.Terminal().Paste(text)
		} else {
			p.PasteImage()
		}
	}
}

func (a *app) openToolSheet(name string) {
	a.tools.sheet.Set(name)
}

func (a *app) toggleToolSheet(name string) {
	if a.tools.sheet.Peek() == name {
		a.tools.sheet.Set("")
		return
	}
	a.tools.sheet.Set(name)
}

func (a *app) confirmQuitAll() {
	a.ch.asker.Ask(dialog.Ask{
		Icon:    dialog.IconClose,
		Title:   "End all sessions and quit?",
		Detail:  "This stops the tuios daemon and closes every running session.",
		Action:  "End all and quit",
		Destroy: true,
		Run: func() {
			a.st.Shutdown(func(error) {
				if a.quit != nil {
					a.quit()
				}
			})
		},
	})
}

func (a *app) toggleScratchPane() {
	sid := a.st.Selected.Peek()
	ss := a.st.Session(sid)
	if ss == nil {
		return
	}
	cl := a.clientForSession(sid)
	if cl == nil {
		if a.notify != nil {
			a.notify(errNoDaemon.Error())
		}
		return
	}
	d := ss.Data.Peek()
	go func() {
		err := cl.Call("scratch", proto.ScratchParams{Session: sid, Dir: d.WorkDir(), From: d.Focus}, nil)
		a.postUI(func() {
			if err != nil {
				if a.notify != nil {
					a.notify(err.Error())
				}
				return
			}
			cl.Refresh()
		})
	}()
}

func (a *app) openConversationsPalette() {
	a.loadEnded()
	list := a.ended.Peek()
	items := make([]*palette.Item, 0, max(len(list), 1))
	for _, c := range list {
		cv := c
		title := cv.Title
		if title == "" {
			title = cv.ID
		}
		items = append(items, (&palette.Item{
			Key:    "conv:" + cv.Agent + ":" + cv.ID,
			Kind:   palette.KindCommand,
			Title:  title,
			Detail: cv.Agent + " · " + proto.ShortDir(cv.Dir),
			NoDot:  true,
		}).OnRun(func() { a.resumeEnded(cv) }))
	}
	if len(items) == 0 {
		items = append(items, (&palette.Item{
			Key:    "conv:empty",
			Kind:   palette.KindCommand,
			Title:  "No ended conversations",
			Detail: "Past agent conversations will appear here",
			NoDot:  true,
		}).OnRun(func() {}))
	}
	a.ch.palette.ShowCustom("Resume conversation", items)
}

func (a *app) openSessionNote() {
	sid := a.st.Selected.Peek()
	if sid == "" {
		return
	}
	a.ask(sid, "get-note", map[string]any{}, func(raw json.RawMessage, err error) {
		var res struct {
			Note string `json:"note"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		if err != nil {
			a.say(plainErr(err))
			return
		}
		a.tools.noteSession = sid
		a.tools.noteDraft.Set(res.Note)
		a.openToolSheet("note")
	})
}

func (a *app) openScrollbackEditor() {
	text := ""
	if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
		if p := a.panes.Pane(ss.Focus.Peek()); p != nil && p.Terminal() != nil {
			text = p.Terminal().Text()
		}
	}
	a.tools.scrollDraft.Set(text)
	a.openToolSheet("scrollback")
}

func (a *app) openPathPicker() {
	dir := ""
	if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
		sd := ss.Data.Peek()
		dir = sd.WorkDir()
	}
	if dir == "" {
		dir, _ = os.Getwd()
	}
	var out []string
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			out = append(out, filepath.Join(dir, e.Name()))
			if len(out) >= 24 {
				break
			}
		}
	}
	a.tools.pathItems.Set(out)
	a.openToolSheet("pickpath")
}

var (
	toolBackdrop = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill),
		s.Align(s.Center), s.Justify(s.Center), s.ZIndex(92))
	toolCard = s.Of(s.Width(480), s.MaxWidth(540), s.Radius(14), s.BorderWidth(1), s.Padding(20), s.Gap(12),
		theme.SoftShadow())
	toolBtn = s.Of(s.Height(30), s.Padding(0, 12), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(12.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.NoShrink(true))
	toolRail = s.Of(s.Position(s.Absolute), s.Top(theme.TopBar), s.Right(0), s.Bottom(0), s.Width(280),
		s.Padding(16), s.Gap(10), s.BorderWidth(0, 0, 0, 1), s.ZIndex(60))
	toolPill = s.Of(s.Position(s.Absolute), s.Bottom(16), s.Right(16), s.Direction(s.Horizontal), s.Align(s.Center),
		s.Gap(8), s.Padding(6, 12), s.Radius(99), s.BorderWidth(1), s.ZIndex(85))
)

func (a *app) parityToolsView() {
	if a.tools == nil {
		return
	}
	ui.Show(a.tools.rightSidebar, func() {
		ui.Column().Style(toolRail, s.Background(theme.SidebarBg), s.BorderColor(theme.Line)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
				ui.Text("Right sidebar").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
				ui.ButtonBase().Style(toolBtn, s.Height(24), s.Padding(0, 8), s.Background(theme.Fill), s.TextColor(theme.Text2)).
					Label("Close right sidebar").OnClick(func() { a.tools.rightSidebar.Set(false) }).
					Children(func() { ui.Text("Close") })
			})
			ui.Text(func() string {
				if ss := a.st.Session(a.st.Selected.Get()); ss != nil {
					return ss.Name.Get() + " · " + strconv.Itoa(len(ss.Panes.Get())) + " panes"
				}
				return "No active session"
			}).Style(s.FontSize(12.5), s.TextColor(theme.Text2))
		})
	})
	ui.Show(a.tools.showKeys, func() {
		ui.Row().Style(toolPill, s.Background(theme.Raised), s.BorderColor(theme.Line2)).Children(func() {
			ui.Text("Keys").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Text3))
			ui.Text(func() string {
				if k := a.tools.keysPressed.Get(); k != "" {
					return k
				}
				return "Press a key"
			}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true))
		})
	})
	ui.Show(a.tools.calm, func() {
		ui.Row().Style(toolPill, s.Bottom(92), s.Background(theme.Raised), s.BorderColor(theme.Line2)).Children(func() {
			ui.Text("Calm").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
			ui.ButtonBase().Style(toolBtn, s.Height(22), s.Padding(0, 8), s.Background(theme.Fill), s.TextColor(theme.Text2)).
				Label("Exit calm").OnClick(func() {
				a.tools.calm.Set(false)
				if a.sh != nil {
					a.sh.SidebarShown.Set(true)
				}
			}).Children(func() { ui.Text("Show chrome") })
		})
	})
	ui.Show(a.tools.pip, func() {
		ui.Column().Style(s.Position(s.Absolute), s.Bottom(20), s.Right(20), s.Width(280), s.Padding(12), s.Gap(6), s.Radius(12),
			s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2), s.ZIndex(86)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
				ui.Text("Picture in picture").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
				ui.ButtonBase().Style(toolBtn, s.Height(22), s.Padding(0, 8), s.Background(theme.Fill), s.TextColor(theme.Text2)).
					Label("Close picture in picture").OnClick(func() { a.tools.pip.Set(false) }).
					Children(func() { ui.Text("Close") })
			})
			ui.Text(func() string {
				if ss := a.st.Session(a.st.Selected.Get()); ss != nil {
					if p := a.st.Pane(ss.Focus.Get()); p != nil {
						return p.Title.Get()
					}
				}
				return "Pinned terminal"
			}).Style(s.FontSize(12), s.TextColor(theme.Text3))
		})
	})
	ui.Show(a.tools.screensaver, func() {
		ui.Column().Style(toolBackdrop, s.Background(theme.Base), s.Gap(8)).
			OnClick(func() { a.tools.screensaver.Set(false) }).Children(func() {
			ui.Text("Screensaver").Style(s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
			ui.Text("Click or press Escape to return.").Style(s.FontSize(13), s.TextColor(theme.Text3))
		})
	})
	ui.DynamicOn(a.tools.sheet.Get, func(which string) {
		if which == "" {
			return
		}
		a.renderToolSheet(which)
	})
}

func (a *app) renderToolSheet(which string) {
	titles := map[string]string{
		"transfers":  "Transfers",
		"cli":        "Install the command",
		"tutor":      "Tutor",
		"theme":      "Edit theme",
		"scrollback": "Edit scrollback",
		"look":       "Choose a look",
		"presets":    "Key presets",
		"pickpath":   "Pick a path",
		"debug":      "Debug",
		"tapes":      "Tapes",
		"note":       "Session note",
	}
	title := titles[which]
	if title == "" {
		return
	}
	closeSheet := func() { a.tools.sheet.Set("") }
	ui.Box().Style(toolBackdrop, s.Background(theme.Scrim)).OnClick(closeSheet).Children(func() {
		ui.Column().Style(toolCard, s.Background(theme.Raised), s.BorderColor(theme.Line2)).
			Focusable().AutoFocus().Label(title).
			OnClick(func() {}).
			OnKey(func(ev ui.KeyEvent) bool {
				if ev.Key == ui.KeyEscape {
					closeSheet()
					return true
				}
				return false
			}).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
				if which != "note" {
					ui.ButtonBase().Style(toolBtn, theme.ButtonHover(), s.Height(28), s.Background(theme.Fill), s.TextColor(theme.Text2)).
						Label("Close").OnClick(closeSheet).Children(func() { ui.Text("Close") })
				}
			})
			switch which {
			case "transfers":
				a.renderTransfersBody()
			case "cli":
				ui.Text("Install the tuios command-line binary into your PATH so any terminal can attach to the daemon.").Style(s.FontSize(13), s.TextColor(theme.Text2))
				ui.ButtonBase().Style(toolBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
					Label("Install now").OnClick(func() {
					exe, err := filepath.Abs(cli.Tuios)
					if err != nil {
						a.notify("Install failed: " + err.Error())
						return
					}
					link := "/usr/local/bin/tuios"
					if runtime.GOOS != "darwin" {
						link = filepath.Join(proto.Home(), ".local", "bin", "tuios")
						if mkErr := os.MkdirAll(filepath.Dir(link), 0o755); mkErr != nil {
							a.notify("Install failed: " + mkErr.Error())
							return
						}
					}
					_ = os.Remove(link)
					if err := os.Symlink(exe, link); err != nil {
						a.notify("Install failed: " + err.Error())
						return
					}
					a.notify("Installed tuios to " + link)
					closeSheet()
				}).Children(func() { ui.Text("Install command") })
			case "tutor":
				ui.Text("Practice core navigation shortcuts: Ctrl+B | is Split right. Ctrl+B - is Split down. Ctrl+Shift+P opens the command palette.").Style(s.FontSize(13), s.TextColor(theme.Text2))
			case "theme":
				ui.Text("Adjust the accent color and appearance for this window.").Style(s.FontSize(13), s.TextColor(theme.Text2))
				ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(6)).Children(func() {
					for _, acc := range settings.Accents {
						col := acc
						active := func() bool { return a.pr.Settings.Get().Accent == col }
						ui.ButtonBase().Style(toolBtn, s.Height(26),
							s.Background(func() s.Color {
								if active() {
									return theme.AccentSoft()
								}
								return theme.Well()
							}),
							s.BorderWidth(1),
							s.BorderColor(func() s.Color {
								if active() {
									return theme.Accent()
								}
								return theme.Line()
							}),
							s.TextColor(func() s.Color {
								if active() {
									return theme.AccentText()
								}
								return theme.Text()
							})).
							AccessSelected(active).
							Label("Accent " + col).OnClick(func() {
							st := a.pr.Settings.Peek().Clone()
							st.Accent = col
							a.pr.Settings.Set(st)
							_ = settings.Save(st)
						}).Children(func() { ui.Text(col) })
					}
				})
			case "look":
				ui.Text("Choose an appearance preset for dark or light mode.").Style(s.FontSize(13), s.TextColor(theme.Text2))
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8)).Children(func() {
					for _, ap := range []string{"system", "dark", "light"} {
						mode := ap
						active := func() bool {
							cur := a.pr.Settings.Get().Appearance
							if cur == "" {
								cur = "system"
							}
							return cur == mode
						}
						label := strings.ToUpper(mode[:1]) + mode[1:]
						ui.ButtonBase().Style(toolBtn,
							s.Background(func() s.Color {
								if active() {
									return theme.AccentSoft()
								}
								return theme.Fill()
							}),
							s.BorderWidth(1),
							s.BorderColor(func() s.Color {
								if active() {
									return theme.Accent()
								}
								return theme.Line()
							}),
							s.TextColor(func() s.Color {
								if active() {
									return theme.AccentText()
								}
								return theme.Text()
							})).
							AccessSelected(active).
							Label("Use " + mode).OnClick(func() {
							st := a.pr.Settings.Peek().Clone()
							st.Appearance = mode
							a.pr.Settings.Set(st)
							_ = settings.Save(st)
						}).Children(func() {
							ui.Text(func() string {
								if active() {
									return label + " ✓"
								}
								return label
							})
						})
					}
				})
			case "presets":
				cur := config.PresetTuios
				if cfg, err := config.LoadUserConfig(); err == nil && cfg.Keybindings.Preset != "" {
					cur = cfg.Keybindings.Preset
				}
				ui.Text("Choose a keybinding preset. This updates your user configuration immediately.").Style(s.FontSize(13), s.TextColor(theme.Text2))
				ui.Column().Style(s.Gap(6)).Children(func() {
					for _, name := range config.Presets() {
						pName := name
						about, _ := config.PresetInfo(pName)
						detail := about.Summary
						if pName == cur {
							detail = locales.KeysPresetInUse(detail)
						}
						bg := theme.Fill
						if pName == cur {
							bg = theme.Well
						}
						ui.ButtonBase().Style(toolBtn, theme.ButtonHover(), s.Width(s.Fill), s.Height(36), s.Justify(s.Start), s.Background(bg), s.TextColor(theme.Text)).
							Label(pName).OnClick(func() {
							a.applyKeybindPreset(pName)
							closeSheet()
						}).Children(func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
								ui.Text(pName).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
								ui.Text(detail).Style(s.FontSize(11.5), s.TextColor(theme.Text3), s.Grow(1))
							})
						})
					}
				})
			case "scrollback":
				ui.Text("Copy or edit captured terminal scrollback.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				ui.TextInputBase(a.tools.scrollDraft).Label("Scrollback text").
					Style(s.Height(110), s.Padding(8), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.FontSize(12), s.TextColor(theme.Text))
				ui.ButtonBase().Style(toolBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
					Label("Copy scrollback").OnClick(func() {
					ui.Current().WriteClipboard(a.tools.scrollDraft.Peek())
					a.notify("Copied scrollback.")
					closeSheet()
				}).Children(func() { ui.Text("Copy all") })
			case "pickpath":
				ui.Text("Choose a file or folder to paste into the focused pane.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				ui.Dynamic(func() {
					paths := a.tools.pathItems.Get()
					if len(paths) == 0 {
						ui.Text("No files in this folder.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
						return
					}
					ui.Column().Style(s.Gap(4)).Children(func() {
						for _, fp := range paths {
							full := fp
							ui.ButtonBase().Style(toolBtn, theme.RowHover(), s.Width(s.Fill), s.Justify(s.Start), s.Background(theme.Well), s.TextColor(theme.Text)).
								Label(filepath.Base(full)).OnClick(func() {
								if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
									fid := ss.Focus.Peek()
									if p := a.panes.Pane(fid); p != nil && p.Terminal() != nil {
										text, refusal := pastequote.Path(a.panes.Hooks.Dialect(fid), full)
										if refusal != "" {
											a.notify(refusal)
										} else {
											p.Terminal().Paste(text)
										}
									}
								}
								closeSheet()
							}).Children(func() { ui.Text(filepath.Base(full)) })
						}
					})
				})
			case "debug":
				sessCount := len(a.st.Sessions.Peek())
				paneCount := 0
				layoutMode := ""
				if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
					paneCount = len(ss.Panes.Peek())
					layoutMode = ss.LayoutMode.Peek()
				}
				connState := "disconnected"
				if a.st.Conn.Peek().Phase == store.Connected {
					connState = "connected"
				}
				ui.Text(fmt.Sprintf("Sessions: %d · Visible panes: %d · Layout: %s", sessCount, paneCount, layoutMode)).
					Style(s.FontSize(13), s.TextColor(theme.Text2))
				ui.Text("Daemon connection: "+connState+".").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
			case "tapes":
				ui.Text("Play a saved terminal tape in the active session.").Style(s.FontSize(13), s.TextColor(theme.Text2))
				dir, tapes := listSavedTapes()
				if len(tapes) == 0 {
					ui.Text("No saved tapes in "+dir+".").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				} else {
					ui.Column().Style(s.Gap(4)).Children(func() {
						for _, tp := range tapes {
							path := tp
							name := strings.TrimSuffix(filepath.Base(path), ".tape")
							ui.ButtonBase().Style(toolBtn, theme.RowHover(), s.Width(s.Fill), s.Justify(s.Start), s.Background(theme.Well), s.TextColor(theme.Text)).
								Label(name).OnClick(func() {
								a.playSavedTape(path)
								closeSheet()
							}).Children(func() { ui.Text(name) })
						}
					})
				}
			case "note":
				saveNote := func() {
					sid := a.tools.noteSession
					a.ask(sid, "set-note", map[string]any{"note": strings.TrimSpace(a.tools.noteDraft.Peek())}, func(_ json.RawMessage, err error) {
						if err != nil {
							a.say(plainErr(err))
							return
						}
						a.say("Saved the session note.")
					})
					closeSheet()
				}
				ui.Text("Keep a short reminder attached to this session.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				ui.TextInputBase(a.tools.noteDraft).Placeholder("What this session is for, or what comes next").OnSubmit(saveNote).
					Label("Session note").Style(s.Height(36), s.Padding(0, 10), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.FontSize(13), s.TextColor(theme.Text))
				ui.Row().Style(s.Direction(s.Horizontal), s.Justify(s.End), s.Align(s.Center), s.Gap(8), s.PaddingTop(10), s.BorderWidth(1, 0, 0, 0), s.BorderColor(theme.Line)).Children(func() {
					ui.ButtonBase().Style(toolBtn, theme.ButtonHover(), s.Background(theme.Fill2), s.TextColor(theme.Text)).
						Label("Cancel").OnClick(closeSheet).Children(func() { ui.Text("Not now") })
					ui.ButtonBase().Style(toolBtn, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
						Label("Save note").OnClick(saveNote).Children(func() { ui.Text("Save") })
				})
			}
		})
	})
}

func (a *app) renderTransfersBody() {
	ui.Dynamic(func() {
		if a.tm == nil {
			ui.Text("No active transfers.").Style(s.FontSize(13), s.TextColor(theme.Text3))
			return
		}
		rows := a.tm.Rows.Get()
		if len(rows) == 0 {
			ui.Text("No file transfers in progress.").Style(s.FontSize(13), s.TextColor(theme.Text3))
			return
		}
		ui.Column().Style(s.Gap(8)).Children(func() {
			for _, r := range rows {
				tr := r
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(8, 10), s.Radius(8),
					s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
						ui.Text(tr.Name).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text))
						ui.Text(tr.State+" · "+transfers.Place(tr.Dst.Host)).Style(s.FontSize(11.5), s.TextColor(theme.Text3))
					})
					if !transfers.Ended(tr.State) {
						ui.ButtonBase().Style(toolBtn, theme.ButtonHover(), s.Height(26), s.Background(theme.Fill), s.TextColor(theme.Text)).
							Label("Cancel transfer").OnClick(func() { a.tm.Cancel(tr.ID) }).
							Children(func() { ui.Text("Cancel") })
					}
				})
			}
			ui.ButtonBase().Style(toolBtn, theme.ButtonHover(), s.Background(theme.Fill), s.TextColor(theme.Text2)).
				Label("Clear finished transfers").OnClick(func() { a.tm.Clear() }).
				Children(func() { ui.Text(locales.TransferClear()) })
		})
	})
}

func (a *app) applyKeybindPreset(name string) {
	go func() {
		cfg, err := config.LoadUserConfig()
		if err == nil {
			target := name
			if target == config.PresetTuios {
				target = ""
			}
			if cfg.Keybindings.Preset != target {
				cfg.Keybindings.Preset = target
				cfg.Keybindings.LeaderKey = ""
				_, err = config.SaveUserConfig(cfg)
			}
		}
		a.postUI(func() {
			if err != nil {
				a.notify(locales.KeysPresetFailed(err.Error()))
				return
			}
			if a.ch != nil && a.ch.reload != nil {
				a.ch.reload()
			}
			a.notify(locales.KeysPresetApplied(name))
		})
	}()
}

func listSavedTapes() (string, []string) {
	p, err := xdg.DataFile("tuios/tapes")
	if err != nil {
		return "tuios/tapes", nil
	}
	dir := filepath.Dir(p)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dir, nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".tape") {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
		if len(out) >= 24 {
			break
		}
	}
	return dir, out
}

func (a *app) playSavedTape(path string) {
	ss := a.st.Session(a.st.Selected.Peek())
	if ss == nil {
		return
	}
	sessName := ss.Name.Peek()
	base := filepath.Base(path)
	go func() {
		out, err := exec.Command(cli.Tuios, "tape", "exec", "--session", sessName, path).CombinedOutput()
		a.postUI(func() {
			if err != nil {
				msg := strings.TrimSpace(string(out))
				if msg == "" {
					msg = err.Error()
				}
				a.notify(msg)
				return
			}
			a.notify(locales.KeysTapePlayed(base))
		})
	}()
}
