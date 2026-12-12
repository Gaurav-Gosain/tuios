package actions

// Registry runs the entries of the table. Make one per app, register the
// handlers of each area at start, and run entries from handlers.
type Registry struct {
	fns map[string]func()
	// Missing runs for an entry nothing runs, as to tell the user. Nil
	// does nothing.
	Missing func(e Entry)
}

// NewRegistry returns a registry with no handlers.
func NewRegistry() *Registry { return &Registry{fns: map[string]func(){}} }

// Handle has fn run the entries ids.
func (r *Registry) Handle(fn func(), ids ...string) {
	for _, id := range ids {
		r.fns[id] = fn
	}
}

// Runs tells whether something runs the entry e.
func (r *Registry) Runs(e Entry) bool {
	return r.fns[e.ID] != nil
}

// Run runs the entry e, or Missing when nothing runs it.
func (r *Registry) Run(e Entry) {
	if fn := r.fns[e.ID]; fn != nil {
		fn()
		return
	}
	if r.Missing != nil {
		r.Missing(e)
	}
}
