//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func (a *app) client() *client.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.localClient
}

func (a *app) clientForSession(sid string) *client.Client {
	if s := a.st.Session(sid); s != nil && s.Host != "" {
		a.mu.Lock()
		rc := a.remoteClients[s.Host]
		a.mu.Unlock()
		if rc != nil {
			return rc
		}
	}
	return a.client()
}

func (a *app) postUI(fn func()) {
	a.mu.Lock()
	dead := a.detached
	ctx := a.uiCtx
	a.mu.Unlock()
	if dead {
		return
	}
	if ctx != nil {
		ctx.Post(fn)
		return
	}
	fn()
}

type keepAwakeReply struct {
	Mode      string `json:"mode"`
	Held      bool   `json:"held"`
	Working   int    `json:"working"`
	Method    string `json:"method"`
	Error     string `json:"error,omitempty"`
	SaveError string `json:"save_error,omitempty"`
}

var keepAwakeModes = []string{config.KeepAwakeOff, config.KeepAwakeAgents, config.KeepAwakeOn}

func defaultKeepAwakeSupported() bool {
	switch runtime.GOOS {
	case "darwin":
		_, err := exec.LookPath("/usr/bin/caffeinate")
		return err == nil
	case "linux":
		if _, err := exec.LookPath("systemd-inhibit"); err != nil {
			return false
		}
		_, err := os.Stat("/run/systemd/system")
		return err == nil
	default:
		return false
	}
}

func keepAwakeLabel(mode string) string {
	switch mode {
	case config.KeepAwakeOn:
		return locales.KeepAwakeOn()
	case config.KeepAwakeBusy:
		return "While panes work"
	case config.KeepAwakeAgents:
		return locales.KeepAwakeAgents()
	default:
		return locales.KeepAwakeOff()
	}
}

func (a *app) keepAwakeSupported() bool {
	if a.keepAwakeSupport != nil {
		return a.keepAwakeSupport()
	}
	return defaultKeepAwakeSupported()
}

func keepAwakeResult(rep keepAwakeReply) string {
	var problems []string
	if rep.Error != "" {
		problems = append(problems, locales.KeepAwakeCannot(rep.Error))
	}
	if rep.SaveError != "" {
		problems = append(problems, locales.KeepAwakeNotSaved(rep.SaveError))
	}
	if len(problems) > 0 {
		return strings.Join(problems, " ")
	}
	return locales.KeepAwakeSet(keepAwakeLabel(rep.Mode))
}

func (a *app) wireGroup3Actions() {
	if a.keepAwakeSupported() {
		a.ch.keepAwakeSupported = a.keepAwakeSupported
		a.ch.keepAwakeMode = func() string {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.keepAwakeMode == "" {
				return config.KeepAwakeOff
			}
			return a.keepAwakeMode
		}
		a.ch.setKeepAwake = func(mode string) { a.setKeepAwake(mode, nil) }
		a.ch.reg.Handle(func() { a.cycleKeepAwake(nil) }, "machine.keepAwake")
	}

	a.ch.reg.Handle(func() { a.openLayoutsPalette(true) }, "layout.save", "layout_prefix_save")
	a.ch.reg.Handle(func() { a.openLayoutsPalette(false) }, "layout.load", "layout_prefix_load")

	a.ch.reg.Handle(func() { a.openBuffersPalette() }, "choose_buffer")
	a.router.Handle(func(keys.Action) { a.openBuffersPalette() }, "choose_buffer")
}

func (a *app) getKeepAwake(done func(keepAwakeReply, error)) {
	cl := a.client()
	if cl == nil {
		if done != nil {
			done(keepAwakeReply{}, errNoDaemon)
		}
		return
	}
	go func() {
		var rep keepAwakeReply
		err := cl.VerbInto("get-keep-awake", map[string]any{}, false, &rep)
		a.postUI(func() {
			if a.client() != cl {
				return
			}
			if err == nil {
				a.mu.Lock()
				a.keepAwakeMode = rep.Mode
				a.keepAwakeLoaded = true
				a.mu.Unlock()
			}
			if done != nil {
				done(rep, err)
			}
		})
	}()
}

func (a *app) setKeepAwake(mode string, done func(error)) {
	cl := a.client()
	if cl == nil {
		if a.notify != nil {
			a.notify(errNoDaemon.Error())
		}
		if done != nil {
			done(errNoDaemon)
		}
		return
	}
	go func() {
		var rep keepAwakeReply
		err := cl.VerbInto("set-keep-awake", map[string]any{"mode": mode}, false, &rep)
		a.postUI(func() {
			if a.client() != cl {
				return
			}
			if err != nil {
				if a.notify != nil {
					a.notify(err.Error())
				}
				if done != nil {
					done(err)
				}
				return
			}
			a.mu.Lock()
			a.keepAwakeMode = rep.Mode
			a.keepAwakeLoaded = true
			a.mu.Unlock()
			if a.notify != nil {
				a.notify(keepAwakeResult(rep))
			}
			if done != nil {
				done(nil)
			}
		})
	}()
}

func (a *app) cycleKeepAwake(done func(error)) {
	a.mu.Lock()
	loaded, cur := a.keepAwakeLoaded, a.keepAwakeMode
	a.mu.Unlock()
	if !loaded {
		a.getKeepAwake(func(rep keepAwakeReply, err error) {
			if err != nil {
				if a.notify != nil {
					a.notify(err.Error())
				}
				if done != nil {
					done(err)
				}
				return
			}
			a.setKeepAwake(nextKeepAwakeMode(rep.Mode), done)
		})
		return
	}
	a.setKeepAwake(nextKeepAwakeMode(cur), done)
}

func nextKeepAwakeMode(cur string) string {
	idx := 0
	for i, m := range keepAwakeModes {
		if m == cur {
			idx = i
			break
		}
	}
	return keepAwakeModes[(idx+1)%len(keepAwakeModes)]
}

func (a *app) openLayoutsPalette(saveFirst bool) {
	sid := a.st.Selected.Peek()
	if sid == "" {
		return
	}
	cl := a.client()
	if cl == nil {
		if a.notify != nil {
			a.notify(errNoDaemon.Error())
		}
		return
	}
	go func() {
		var saved []proto.SavedLayout
		err := cl.Call("layout.list", proto.LayoutTemplateParams{Session: sid}, &saved)
		a.postUI(func() {
			if err != nil {
				if a.notify != nil {
					a.notify(err.Error())
				}
				return
			}
			items := make([]*palette.Item, 0, len(saved)+1)
			saveItem := (&palette.Item{
				Key:    "layout:save",
				Kind:   palette.KindCommand,
				Title:  "Save this layout",
				Detail: "Save the panes of this session",
				NoDot:  true,
			}).OnRun(func() { a.promptSaveLayout(sid) })
			if saveFirst {
				items = append(items, saveItem)
			}
			for _, l := range saved {
				name := l.Name
				detail := locales.LayoutPanes(l.Panes)
				if age := formatLayoutAge(l.SavedAt); age != "" {
					detail += " · " + age
				}
				items = append(items, (&palette.Item{
					Key:    "layout:" + name,
					Kind:   palette.KindCommand,
					Title:  name,
					Detail: detail,
					NoDot:  true,
				}).OnRun(func() { a.loadSavedLayout(sid, name, nil) }))
				items = append(items, (&palette.Item{
					Key:    "layout:delete:" + name,
					Kind:   palette.KindCommand,
					Title:  "Delete layout: " + name,
					Detail: "Remove saved layout",
					NoDot:  true,
				}).OnRun(func() { a.deleteSavedLayout(sid, name) }))
			}
			if !saveFirst {
				items = append(items, saveItem)
			}
			a.ch.palette.ShowCustomWithCreate(
				locales.LayoutsLabel(),
				items,
				func(name string) string { return fmt.Sprintf("Save this layout as %q", name) },
				func(name string) { a.saveLayoutNamed(sid, name, nil) },
			)
		})
	}()
}

func (a *app) promptSaveLayout(sid string) {
	a.ch.asker.Ask(dialog.Ask{
		Title:       "Save this layout",
		Detail:      locales.PromptSaveLayoutDetail(),
		Placeholder: locales.PromptSaveLayoutPlaceholder(),
		Action:      "Save",
		RunText: func(name string) {
			a.saveLayoutNamed(sid, name, nil)
		},
	})
}

func (a *app) saveLayoutNamed(sid, name string, done func(error)) {
	name = strings.TrimSpace(name)
	if name == "" || sid == "" {
		if done != nil {
			done(nil)
		}
		return
	}
	cl := a.client()
	if cl == nil {
		if done != nil {
			done(errNoDaemon)
		}
		return
	}
	go func() {
		err := cl.Call("layout.save", proto.LayoutTemplateParams{Session: sid, Name: name}, nil)
		a.postUI(func() {
			if err != nil {
				if a.notify != nil {
					a.notify(err.Error())
				}
				if done != nil {
					done(err)
				}
				return
			}
			if a.notify != nil {
				a.notify(locales.ToastLayoutSaved(name))
			}
			if done != nil {
				done(nil)
			}
		})
	}()
}

func (a *app) deleteSavedLayout(sid, name string) {
	if name == "" || sid == "" {
		return
	}
	cl := a.clientForSession(sid)
	if cl == nil {
		return
	}
	go func() {
		err := cl.Call("layout.delete", proto.LayoutTemplateParams{Session: sid, Name: name}, nil)
		a.postUI(func() {
			if err != nil {
				if a.notify != nil {
					a.notify(err.Error())
				}
				return
			}
			if a.notify != nil {
				a.notify("Deleted layout " + name + ".")
			}
		})
	}()
}

func formatLayoutAge(ms int64) string {
	if ms <= 0 {
		return ""
	}
	t := time.UnixMilli(ms)
	if ms < 1e11 {
		t = time.Unix(ms, 0)
	}
	if t.Year() < 2020 {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func (a *app) loadSavedLayout(sid, name string, done func(error)) {
	if name == "" || sid == "" {
		if done != nil {
			done(nil)
		}
		return
	}
	cl := a.client()
	if cl == nil {
		if done != nil {
			done(errNoDaemon)
		}
		return
	}
	go func() {
		err := cl.Call("layout.load", proto.LayoutTemplateParams{Session: sid, Name: name}, nil)
		a.postUI(func() {
			if err != nil {
				if a.notify != nil {
					a.notify(err.Error())
				}
				if done != nil {
					done(err)
				}
				return
			}
			if a.notify != nil {
				a.notify(locales.ToastLayoutLoaded(name))
			}
			if done != nil {
				done(nil)
			}
		})
	}()
}

type bufferEntry struct {
	Name   string `json:"name"`
	Sample string `json:"sample"`
	Bytes  int    `json:"bytes"`
}

func (a *app) openBuffersPalette() {
	sid := a.st.Selected.Peek()
	if sid == "" {
		return
	}
	cl := a.client()
	if cl == nil {
		if a.notify != nil {
			a.notify(errNoDaemon.Error())
		}
		return
	}
	go func() {
		var res struct {
			Buffers []bufferEntry `json:"buffers"`
		}
		err := cl.VerbInto("list-buffers", map[string]any{}, false, &res)
		a.postUI(func() {
			if err != nil || len(res.Buffers) == 0 {
				if a.notify != nil {
					a.notify(locales.KeysNoBuffer())
				}
				return
			}
			items := make([]*palette.Item, 0, len(res.Buffers))
			for _, b := range res.Buffers {
				name := b.Name
				title := strings.Join(strings.Fields(b.Sample), " ")
				if title == "" {
					title = name
				}
				items = append(items, (&palette.Item{
					Key:    "buf:" + name,
					Kind:   palette.KindCommand,
					Title:  title,
					Detail: name + " · " + strconv.Itoa(b.Bytes) + " B",
					NoDot:  true,
				}).OnRun(func() { a.pasteNamedBuffer(sid, name, nil) }))
			}
			a.ch.palette.ShowCustom(locales.KeysBuffersLabel(), items)
		})
	}()
}

func (a *app) pasteNamedBuffer(sid, name string, done func(error)) {
	cl := a.client()
	if cl == nil {
		if done != nil {
			done(errNoDaemon)
		}
		return
	}
	focus := ""
	if ss := a.st.Session(sid); ss != nil {
		focus = ss.Focus.Peek()
	}
	params := map[string]any{"session": cl.SessionName(sid)}
	if focus != "" {
		params["window"] = focus
	}
	if name != "" {
		params["name"] = name
	}
	go func() {
		err := cl.VerbInto("paste-buffer", params, false, nil)
		a.postUI(func() {
			if err != nil && a.notify != nil {
				a.notify(locales.KeysNoBuffer())
			}
			if done != nil {
				done(err)
			}
		})
	}()
}
