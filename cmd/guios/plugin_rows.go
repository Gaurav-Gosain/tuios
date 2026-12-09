package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/herdrcli"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type pluginRow struct {
	plugin, entry, placement, label string
	pane                            bool
}

type pluginList struct {
	Plugins []struct {
		PluginID  string   `json:"plugin_id"`
		Name      string   `json:"name"`
		Enabled   bool     `json:"enabled"`
		Platforms []string `json:"platforms"`
		Warnings  []string `json:"warnings"`
		Actions   []struct {
			ID        string   `json:"id"`
			Title     string   `json:"title"`
			Platforms []string `json:"platforms"`
		} `json:"actions"`
		Panes []struct {
			ID        string   `json:"id"`
			Title     string   `json:"title"`
			Placement string   `json:"placement"`
			Platforms []string `json:"platforms"`
		} `json:"panes"`
	} `json:"plugins"`
}

func thisPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	}
	return "linux"
}

func runsHere(item, plugin []string) bool {
	list := item
	if list == nil {
		list = plugin
	}
	return list == nil || slices.Contains(list, thisPlatform())
}

func pluginRowsOf(l pluginList) []pluginRow {
	var out []pluginRow
	for _, p := range l.Plugins {
		if !p.Enabled || slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.HasPrefix(w, "manifest unavailable") }) {
			continue
		}
		for _, x := range p.Actions {
			if runsHere(x.Platforms, p.Platforms) {
				out = append(out, pluginRow{plugin: p.PluginID, entry: x.ID, label: p.Name + ": " + x.Title})
			}
		}
		for _, x := range p.Panes {
			if runsHere(x.Platforms, p.Platforms) {
				out = append(out, pluginRow{plugin: p.PluginID, entry: x.ID, placement: x.Placement, label: p.Name + ": " + x.Title, pane: true})
			}
		}
	}
	return out
}

func (a *App) loadPlugins() {
	if a.tk.reg == nil || a.tk.reg.GetConfig() == nil || len(a.tk.reg.GetConfig().Plugins.Enabled) == 0 {
		a.plugins = nil
		return
	}
	go func() {
		var l pluginList
		if pluginRequest("plugin.list", map[string]any{}, &l) != nil {
			return
		}
		rows := pluginRowsOf(l)
		a.update(func() { a.plugins, a.rev = rows, a.rev+1 })
	}()
}

func (a *App) pluginItems(s *proto.Session) []paletteItem {
	if s == nil || a.hostOf(s.ID).remote() {
		return nil
	}
	var out []paletteItem
	for _, r := range a.plugins {
		if r.pane {
			out = append(out, paletteItem{title: r.label, detail: locales.PluginPaneDetail(r.placement), words: "plugin pane " + r.label,
				run: func() { a.openPluginPane(a.session(a.selected), r.plugin, r.entry, r.placement, r.label) }})
			continue
		}
		out = append(out, paletteItem{title: r.label, detail: locales.PluginActionDetail(), words: "plugin " + r.label,
			run: func() { a.invokePluginAction(a.session(a.selected), r.plugin, r.entry, r.label) }})
	}
	return out
}

func pluginRequest(method string, params map[string]any, out any) error {
	sock, err := session.GetSocketPath()
	if err != nil {
		return err
	}
	resp, err := herdrcli.Request(session.HerdrSocketPath(sock), method, params, 30*time.Second)
	if err != nil {
		return errors.New(locales.PluginNoDaemon())
	}
	if e, ok := resp["error"].(map[string]any); ok {
		return fmt.Errorf("%v", e["message"])
	}
	if out == nil {
		return nil
	}
	var body any = resp
	if r, ok := resp["result"]; ok {
		body = r
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (a *App) pluginCall(method string, params map[string]any, done func(error)) {
	go func() {
		err := pluginRequest(method, params, nil)
		a.update(func() { done(err) })
	}()
}

func (a *App) pluginContext(s *proto.Session, source string) map[string]any {
	ctx := map[string]any{"invocation_source": source}
	if s != nil {
		if p := a.focusOf(s); p != "" {
			ctx["focused_pane_id"] = p
		}
	}
	return ctx
}

func (a *App) invokePluginAction(s *proto.Session, pluginID, action, label string) {
	if s == nil || a.hostOf(s.ID).remote() {
		a.toast(locales.PluginNeedsLocal(label))
		return
	}
	params := map[string]any{"action_id": action, "context": a.pluginContext(s, "palette")}
	if pluginID != "" {
		params["plugin_id"] = pluginID
	}
	a.pluginCall("plugin.action.invoke", params, func(err error) {
		if err != nil {
			a.toast(locales.CommandEntryFailed(label, err.Error()))
		}
	})
}

func (a *App) openPluginPane(s *proto.Session, pluginID, entry, placement, label string) {
	if s == nil || a.hostOf(s.ID).remote() {
		a.toast(locales.PluginNeedsLocal(label))
		return
	}
	params := map[string]any{"plugin_id": pluginID, "entrypoint": entry, "focus": true}
	if placement == "split" || placement == "zoomed" {
		if p := a.focusOf(s); p != "" {
			params["target_pane_id"] = p
		}
	}
	a.pluginCall("plugin.pane.open", params, func(err error) {
		if err != nil {
			a.toast(locales.CommandEntryFailed(label, err.Error()))
		}
	})
}
