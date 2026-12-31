package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/desktop"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/files"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/look"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/navigator"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/scrollback"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tmlview"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/tray"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func (a *app) onStoreTML(m proto.Message) {
	if m.Daemon == nil || m.Daemon.TML == nil || m.Daemon.TML.Surface == "" {
		return
	}
	a.mu.Lock()
	v := a.tmlViews[m.Daemon.TML.Surface]
	a.mu.Unlock()
	if v != nil {
		v.Event(m.Daemon.TML)
	}
}

type liveTMLVerbs struct{ a *app }

func (v liveTMLVerbs) VerbInto(name string, params map[string]any, asPerson bool, out any) error {
	v.a.mu.Lock()
	cl := v.a.localClient
	v.a.mu.Unlock()
	if cl == nil {
		return errNoDaemon
	}
	return cl.VerbInto(name, params, asPerson, out)
}

func (v liveTMLVerbs) Verb(name string, params map[string]any, asPerson bool) (json.RawMessage, error) {
	v.a.mu.Lock()
	cl := v.a.localClient
	v.a.mu.Unlock()
	if cl == nil {
		return nil, errNoDaemon
	}
	return cl.Verb(name, params, asPerson)
}

func (v liveTMLVerbs) HumanNonce() (string, error) {
	v.a.mu.Lock()
	cl := v.a.localClient
	v.a.mu.Unlock()
	if cl == nil {
		return "", errNoDaemon
	}
	return cl.HumanNonce()
}

func (a *app) tmlViewFor(surface, placement string) *tmlview.View {
	a.mu.Lock()
	if existing := a.tmlViews[surface]; existing != nil {
		a.mu.Unlock()
		return existing
	}
	v := tmlview.New(tmlview.Options{
		Verbs:     liveTMLVerbs{a: a},
		Surface:   surface,
		Placement: placement,
		Mono:      a.pr.Settings.Peek().FontFamily,
		Toast:     a.notify,
	})
	a.tmlViews[surface] = v
	a.mu.Unlock()
	return v
}

func (a *app) dropTMLView(surface string) {
	a.mu.Lock()
	delete(a.tmlViews, surface)
	a.mu.Unlock()
}

func (a *app) tmlSlot(p slot.Pane) {
	surf := p.Data.Peek().Surface
	v := a.tmlViewFor(surf, "pane")
	ui.OnCleanup(func() { a.dropTMLView(surf) })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Pane)).Children(func() {
		slot.Header(p)
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			v.View()
		})
	})
}

func (a *app) closeTopPopup() {
	ss := a.st.Session(a.st.Selected.Peek())
	if ss == nil {
		return
	}
	pops := ss.Data.Peek().Popups
	if len(pops) == 0 {
		return
	}
	top := pops[len(pops)-1]
	a.st.ClosePane(top.ID)
}

type popupKey struct {
	id, surface, title, process string
}

func (a *app) popupOverlay() {
	ui.DynamicOn(func() popupKey {
		ss := a.st.Session(a.st.Selected.Get())
		if ss == nil {
			return popupKey{}
		}
		pops := ss.Data.Get().Popups
		if len(pops) == 0 {
			return popupKey{}
		}
		pop := pops[len(pops)-1]
		return popupKey{id: pop.ID, surface: pop.Surface, title: pop.Title, process: pop.Process}
	}, func(pop popupKey) {
		if pop.id == "" {
			return
		}
		title := pop.title
		if title == "" {
			title = "Popup"
		}
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Background(s.RGBA(0, 0, 0, 0.52)), s.Align(s.Center), s.Justify(s.Center), s.ZIndex(40)).
			OnKey(func(ev ui.KeyEvent) bool {
				if ev.Mods == 0 && ev.Key == ui.KeyEscape {
					a.closeTopPopup()
					return true
				}
				return false
			}).
			Children(func() {
				panelW, panelH := s.Width(s.Percent(78)), s.Height(s.Percent(76))
				maxW, maxH := s.MaxWidth(1080), s.MaxHeight(720)
				if pop.surface != "" {
					panelW, panelH = s.Width(680), s.Height(400)
					maxW, maxH = s.MaxWidth(760), s.MaxHeight(480)
				}
				ui.Column().Style(panelW, panelH, maxW, maxH,
					s.Radius(theme.PaneRadius), s.Background(theme.Pane), s.BorderWidth(1), s.BorderColor(theme.Line2),
					s.Overflow(s.Clip), theme.MotionFadeStyle()).Label("Popup " + title).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Height(40), s.Padding(0, 14), s.Gap(8), s.Align(s.Center),
						s.Background(theme.PaneHdr), s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line), s.NoShrink(true)).Children(func() {
						ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"))
						ui.ButtonBase().Style(s.Height(26), s.Padding(0, 10), s.Radius(6), s.Background(theme.Fill),
							s.BorderWidth(1), s.BorderColor(theme.Line), s.TextColor(theme.Text2), s.FontSize(12), s.Cursor(s.CursorPointer)).
							Label("Close popup").OnClick(a.closeTopPopup).
							Children(func() { ui.Text("Close") })
					})
					if pop.surface != "" {
						v := a.tmlViewFor(pop.surface, "popup")
						ui.OnCleanup(func() { a.dropTMLView(pop.surface) })
						ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
							v.View()
						})
					} else {
						ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(pop.process).Style(s.FontSize(13), s.TextColor(theme.Text2))
						})
					}
				})
			})
	})
}

func (a *app) openNavigator(scope string) {
	if a.nv == nil {
		a.nv = navigator.New(a.st, navigator.Options{
			Preview: a.navigatorPreview,
		})
	}
	a.navMounted.Set(true)
	a.nv.Open(scope)
}

func (a *app) navigatorPreview(sessID, paneID string) {
	key := sessID + "/" + paneID
	a.mu.Lock()
	sig := a.navCaptures[key]
	if sig == nil {
		sig = ui.NewSignal("")
		a.navCaptures[key] = sig
	}
	a.mu.Unlock()
	if sig.Peek() == "" {
		ctx := a.uiCtx
		a.st.Capture(sessID, paneID, 0, 200, func(raw json.RawMessage, err error) {
			if err != nil {
				return
			}
			lines := scrollback.ParseLines(raw)
			if len(lines) > 28 {
				lines = lines[len(lines)-28:]
			}
			parts := make([]string, len(lines))
			for i, l := range lines {
				parts[i] = l.Text
			}
			text := strings.TrimSpace(strings.Join(parts, "\n"))
			if text == "" {
				text = "(empty pane)"
			}
			apply := func() { sig.Set(text) }
			if ctx != nil {
				ctx.Post(apply)
				return
			}
			apply()
		})
	}
	mono := a.pr.Settings.Peek().FontFamily
	if mono == "" {
		mono = "JetBrainsMono Nerd Font Mono"
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Well)).Children(func() {
		if p := a.st.Pane(paneID); p != nil {
			d := p.Data.Peek()
			meta := d.Process
			if d.Dir != "" {
				if meta != "" {
					meta += " · "
				}
				meta += proto.ShortDir(d.Dir)
			}
			if meta != "" {
				ui.Row().Style(s.Direction(s.Horizontal), s.Padding(7, 12), s.Align(s.Center), s.Background(theme.PaneHdr),
					s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line), s.NoShrink(true)).Children(func() {
					ui.Text(meta).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"))
				})
			}
		}
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				text := sig.Get()
				if text == "" {
					ui.Text("Capturing pane…").Style(s.Padding(12, 14), s.Font(mono), s.FontSize(11.5), s.TextColor(theme.Text4))
					return
				}
				ui.Column().Style(s.Padding(10, 12), s.Gap(2), s.Width(s.Fill)).Children(func() {
					for _, ln := range strings.Split(text, "\n") {
						ui.Text(ln).Style(s.Font(mono), s.FontSize(11.5), s.LineHeight(1.38), s.TextColor(theme.Text2), s.SingleLine(true), s.Ellipsis("…"))
					}
				})
			})
		})
	})
}

func (a *app) openScrollback() {
	ss := a.st.Session(a.st.Selected.Peek())
	if ss == nil {
		if a.notify != nil {
			a.notify("No session is selected.")
		}
		return
	}
	paneID := ss.Focus.Peek()
	if paneID == "" {
		panes := ss.Panes.Peek()
		if len(panes) > 0 {
			paneID = panes[0]
		}
	}
	if paneID == "" {
		if a.notify != nil {
			a.notify("No pane is focused.")
		}
		return
	}
	title := paneID
	if p := a.st.Pane(paneID); p != nil {
		d := p.Data.Peek()
		if name := d.PaneName(); name != "" {
			title = name
		}
	}
	if a.scrollBrowser == nil {
		a.scrollBrowser = scrollback.New(scrollback.Options{
			Capture: a.st.Capture,
			Notify:  a.notify,
			Mono:    a.pr.Settings.Peek().FontFamily,
		})
	}
	a.scrollMounted.Set(true)
	a.scrollBrowser.Show(ss.ID, paneID, title)
}

func (a *app) loadEnded() {
	a.mu.Lock()
	cl := a.localClient
	a.mu.Unlock()
	if cl == nil {
		return
	}
	go func() {
		var list []proto.Conversation
		if err := cl.Call("conversations", nil, &list); err != nil {
			return
		}
		apply := func() { a.ended.Set(list) }
		if a.uiCtx != nil {
			a.uiCtx.Post(apply)
			return
		}
		apply()
	}()
}

func (a *app) resumeEnded(cv proto.Conversation) {
	a.mu.Lock()
	cl := a.localClient
	a.mu.Unlock()
	if cl == nil {
		return
	}
	go func() {
		var sess proto.Session
		err := cl.Call("conversation.resume", proto.ConversationParams{Agent: cv.Agent, ID: cv.ID}, &sess)
		apply := func() {
			if err != nil {
				if a.notify != nil {
					a.notify(err.Error())
				}
				return
			}
			if sess.ID != "" {
				a.st.Select(sess.ID)
			}
			a.loadEnded()
		}
		if a.uiCtx != nil {
			a.uiCtx.Post(apply)
			return
		}
		apply()
	}()
}

func (a *app) archiveEnded(cv proto.Conversation, archived bool) {
	a.mu.Lock()
	cl := a.localClient
	a.mu.Unlock()
	if cl == nil {
		return
	}
	go func() {
		_ = cl.Call("conversation.archive", proto.ConversationParams{Agent: cv.Agent, ID: cv.ID, Archived: archived}, nil)
		a.loadEnded()
	}()
}

func (a *app) openQuickLook(filePath string) {
	a.openQuickLookAt(filePath, 0)
}

func (a *app) openQuickLookAt(filePath string, line int) {
	if filePath == "" {
		return
	}
	if a.lookPanel == nil {
		a.lookPanel = look.NewPanel(look.Options{
			Mono:   a.pr.Settings.Peek().FontFamily,
			OnOpen: func(p string) { a.openQuickLook(p) },
		})
	}
	a.lookMounted.Set(true)
	if a.uiCtx != nil {
		a.uiCtx.Post(func() { a.lookPanel.OpenAt(filePath, line) })
		return
	}
	a.lookPanel.OpenAt(filePath, line)
}

func (a *app) saveFile(host, filePath, baseHash, content string, force bool) (string, string, error) {
	if filePath == "" {
		return "", "", errors.New("no file path is set")
	}
	if host != "" {
		r := a.ag.Remote(host)
		if r == nil {
			return "", "", errors.New("remote machine is not connected")
		}
		if !force && baseHash != "" {
			var cur struct {
				Content string `json:"content"`
			}
			if err := r.Call("file-read", map[string]any{"path": filePath}, &cur); err == nil {
				if raw, derr := base64.StdEncoding.DecodeString(cur.Content); derr == nil && git.Hash(raw) != baseHash {
					return "", string(raw), files.ErrFileChanged
				}
			}
		}
		if err := r.Call("file-write", map[string]any{
			"path":    filePath,
			"content": base64.StdEncoding.EncodeToString([]byte(content)),
		}, nil); err != nil {
			return "", "", err
		}
		return git.Hash([]byte(content)), "", nil
	}
	a.mu.Lock()
	cl := a.localClient
	a.mu.Unlock()
	if cl == nil {
		return "", "", errNoDaemon
	}
	var newHash string
	err := cl.Call("fs.write", proto.FSWriteParams{
		Path:  filePath,
		Hash:  baseHash,
		Text:  content,
		Force: force || baseHash == "",
	}, &newHash)
	if err != nil {
		if errors.Is(err, git.ErrChanged) || strings.Contains(err.Error(), git.ErrChanged.Error()) {
			var cur proto.FSRead
			_ = cl.Call("fs.read", proto.FSReadParams{Path: filePath, Max: 4 << 20}, &cur)
			return "", string(cur.Data), files.ErrFileChanged
		}
		return "", "", err
	}
	if newHash == "" {
		newHash = git.Hash([]byte(content))
	}
	return newHash, "", nil
}

func (a *app) InstallDesktop(plat desktop.Platform) {
	if plat == nil {
		return
	}
	plat.SetMenu(desktop.BuildMenu(a.ch.reg))
	a.applyTray(plat)
	plat.OnNotificationClick(func(id string) {
		it, ok := a.findTrayItem(id)
		if !ok {
			return
		}
		a.showMain()
		if it.RowKey != "" {
			a.ag.Select(it.RowKey)
		}
		a.openMode("agents")
	})
	plat.OnNotificationAction(func(id, action, text string) {
		it, ok := a.findTrayItem(id)
		if !ok {
			return
		}
		choice, idx, ok := resolveNotificationAction(it, action, text)
		if !ok {
			return
		}
		if it.RowKey == "" {
			return
		}
		a.ag.AnswerRowWithID(it.RowKey, it.QuestionID, choice, idx, func(err error) {
			if err != nil && a.notify != nil {
				a.notify(err.Error())
			}
		})
	})
}

func (a *app) applyTray(plat desktop.Platform) {
	if err := plat.AttachTray(a.trayCtrl); err != nil {
		a.notify("The tray icon is unavailable. Restart guios and try again.")
	}
}

func (a *app) findTrayItem(id string) (tray.Item, bool) {
	for _, it := range a.trayCtrl.Items.Peek() {
		if it.ID == id {
			return it, true
		}
	}
	return tray.Item{}, false
}

func resolveNotificationAction(it tray.Item, action, text string) (choice string, idx int, ok bool) {
	if strings.HasPrefix(action, "opt:") {
		n, err := strconv.Atoi(strings.TrimPrefix(action, "opt:"))
		if err == nil && n >= 0 && n < len(it.Options) {
			val := it.Options[n].Value
			if val == "" {
				val = it.Options[n].Label
			}
			return val, n, true
		}
		return "", -1, false
	}
	if strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text), -1, true
	}
	for i, opt := range it.Options {
		if strings.EqualFold(opt.Label, action) || strings.EqualFold(opt.Value, action) {
			val := opt.Value
			if val == "" {
				val = opt.Label
			}
			return val, i, true
		}
	}
	return "", -1, false
}
