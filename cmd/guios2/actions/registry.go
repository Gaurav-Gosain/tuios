package actions

import (
	"iter"
	"maps"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// Registry runs the entries of the table. Make one per app, register the
// handlers of each area at start, and run entries from handlers.
type Registry struct {
	fns map[string]func()
	// Missing runs for an entry nothing runs, as to tell the user. Nil
	// does nothing.
	Missing func(e Entry)
	// Ran, when not nil, is told the id of each entry Run runs, as for a
	// tour that waits for the user to try a key.
	Ran func(id string)
	// Command runs an entry of [[keybindings.command]] by its action,
	// "command:" and its name. The config can gain one at any time, so no
	// handler holds them.
	Command func(action string)
}

// NewRegistry returns a registry with no handlers.
func NewRegistry() *Registry { return &Registry{fns: map[string]func(){}} }

// Handle has fn run the entries ids.
func (r *Registry) Handle(fn func(), ids ...string) {
	for _, id := range ids {
		r.fns[id] = fn
	}
}

// IDs returns the registered command names, including keyboard-only commands.
func (r *Registry) IDs() iter.Seq[string] { return maps.Keys(r.fns) }

// Runs tells whether something runs the entry e.
func (r *Registry) Runs(e Entry) bool {
	return r.fns[e.ID] != nil || r.command(e.ID)
}

func (r *Registry) command(id string) bool {
	return r.Command != nil && strings.HasPrefix(id, config.CommandActionPrefix)
}

// Run runs the entry e, or Missing when nothing runs it.
func (r *Registry) Run(e Entry) {
	if fn := r.fns[e.ID]; fn != nil {
		fn()
		r.Saw(e.ID)
		return
	}
	if r.command(e.ID) {
		r.Command(e.ID)
		r.Saw(e.ID)
		return
	}
	if r.Missing != nil {
		r.Missing(e)
	}
}

// Saw tells Ran that the entry id ran by another way than Run, as a key
// that opens the palette itself.
func (r *Registry) Saw(id string) {
	if r != nil && r.Ran != nil && id != "" {
		r.Ran(id)
	}
}
