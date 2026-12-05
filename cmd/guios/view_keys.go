package main

import (
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var defaultRegistry = sync.OnceValue(func() *config.KeybindRegistry {
	return config.NewKeybindRegistry(config.DefaultConfig())
})

func chordFor(k string) (keyChord, bool) {
	k = normKey(config.ResolveMod(k))
	if mods, key, ok := leaderChord(k); ok {
		return keyChord{mods, key}, true
	}
	head, last := "", k
	if i := strings.LastIndex(k, "+"); i > 0 && i < len(k)-1 {
		head, last = k[:i+1], k[i+1:]
	}
	if r := []rune(last); len(r) == 1 && unicode.IsUpper(r[0]) {
		if mods, key, ok := leaderChord(head + "shift+" + strings.ToLower(last)); ok {
			return keyChord{mods, key}, true
		}
	}
	for key, c := range usChars {
		if c[1] == last {
			if mods, _, ok := leaderChord(head + "shift+a"); ok {
				return keyChord{mods, key}, true
			}
		}
	}
	return keyChord{}, false
}

func (a *App) viewHit(el ui.Element, t config.Table, action string, native ...keyChord) bool {
	reg := a.tk.reg
	hit := false
	if reg == nil || slices.Equal(reg.Keys(t, action), defaultRegistry().Keys(t, action)) {
		for _, c := range native {
			if reg != nil {
				if s, ok := keyString(c.mods, c.key); ok {
					if other := reg.Action(t, s); other != "" && other != action {
						continue
					}
				}
			}
			hit = el.Shortcut(c.mods, c.key) || hit
		}
		return hit
	}
	for _, k := range reg.Keys(t, action) {
		if c, ok := chordFor(k); ok {
			hit = el.Shortcut(c.mods, c.key) || hit
		}
	}
	return hit
}

func (a *App) viewKey(t config.Table, k string, native map[string]string) (string, bool) {
	reg := a.tk.reg
	if reg == nil {
		return k, true
	}
	def := defaultRegistry()
	act, was := reg.Action(t, k), def.Action(t, k)
	if act == was {
		return k, true
	}
	if act == "" {
		return "", false
	}
	if n, ok := native[act]; ok {
		return n, true
	}
	if keys := def.Keys(t, act); len(keys) > 0 {
		return keys[0], true
	}
	return k, true
}
