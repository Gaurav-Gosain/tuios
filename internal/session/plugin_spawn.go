package session

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

type spawnHookFunc = func(plan herdrplugin.SpawnPlan) (herdrplugin.SpawnChange, bool)

func (m *Manager) spawnHook(plan herdrplugin.SpawnPlan) (herdrplugin.SpawnChange, bool) {
	if src := m.spawnHookSource.Load(); src != nil {
		return (*src)(plan)
	}
	return herdrplugin.SpawnChange{}, false
}

func (h *pluginHost) spawnHook(plan herdrplugin.SpawnPlan) (herdrplugin.SpawnChange, bool) {
	h.mu.Lock()
	on := h.running && len(h.enabled) > 0
	h.mu.Unlock()
	if !on {
		return herdrplugin.SpawnChange{}, false
	}
	var hooks []herdrplugin.Entry
	for _, e := range h.entries(false) {
		if e.Runnable() && len(e.Plugin.Spawn) > 0 {
			hooks = append(hooks, e)
		}
	}
	if len(hooks) == 0 {
		return herdrplugin.SpawnChange{}, false
	}
	sortx.SortFunc(hooks, func(a, b herdrplugin.Entry) int { return strings.Compare(a.Plugin.PluginID, b.Plugin.PluginID) })
	ctx, cancel := context.WithTimeout(context.Background(), herdrplugin.SpawnLimit)
	defer cancel()
	dirs := h.pluginDirs()
	var total herdrplugin.SpawnChange
	changed := false
	for _, e := range hooks {
		p := e.Plugin
		for _, w := range p.Spawn {
			if p.Supported(w.Platforms, "spawn") != nil {
				continue
			}
			ch, err := herdrplugin.RunSpawn(ctx, p, w.Command, h.baseEnv(p, dirs), plan)
			if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				log.Printf("[PLUGINS] the spawn hook of %s took longer than %s. The pane starts unchanged", p.PluginID, herdrplugin.SpawnLimit)
				return herdrplugin.SpawnChange{}, false
			}
			if err != nil {
				log.Printf("[PLUGINS] the spawn hook of %s failed: %v. The pane starts without its change", p.PluginID, err)
				continue
			}
			total.Apply(ch)
			changed = true
		}
	}
	return total, changed
}

func identityName(k string) bool {
	return strings.HasPrefix(k, "TUIOS_") || strings.HasPrefix(k, "HERDR_")
}

func hookVars(ch herdrplugin.SpawnChange) (env, unset []string) {
	keys := make([]string, 0, len(ch.Env))
	for k := range ch.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if k == "" || strings.ContainsAny(k, "=\x00") || identityName(k) {
			log.Printf("[PLUGINS] a spawn hook tried to set %q. tuios keeps its own value", k)
			continue
		}
		env = append(env, k+"="+ch.Env[k])
	}
	for _, k := range ch.Unset {
		if identityName(k) {
			log.Printf("[PLUGINS] a spawn hook tried to unset %q. tuios keeps its own value", k)
			continue
		}
		unset = append(unset, k)
	}
	return env, unset
}
