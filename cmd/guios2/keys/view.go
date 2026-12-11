package keys

import (
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var defaultRegistry = sync.OnceValue(func() *config.KeybindRegistry {
	return config.NewKeybindRegistry(config.DefaultConfig())
})

// ViewKey maps a key typed in a view with keys of its own, as copy mode,
// to the key that view knows for the action the user bound it to in table
// t. native names the view's key for an action whose first default key is
// not it. ok is false for a key the user unbound.
func (r *Router) ViewKey(t config.Table, k string, native map[string]string) (string, bool) {
	if r.reg == nil {
		return k, true
	}
	def := defaultRegistry()
	act, was := r.reg.Action(t, k), def.Action(t, k)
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
