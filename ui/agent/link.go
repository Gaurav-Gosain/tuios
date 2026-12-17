package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tuios.dev/ui"
)

// Link connects a running app to agents. The app calls Begin before each
// draw and End after it. Begin turns reports on only while an agent waits
// for a frame, so a link costs one atomic load per draw otherwise.
type Link struct {
	// Post delivers an event to the app's update loop. It must be safe to
	// call from any goroutine. In a Bubble Tea app it is Program.Send: the
	// model takes the ui.Event message like input, and draws after it.
	Post func(ui.Event)
	// Allow, when set, checks each step before it runs. An error refuses
	// the step.
	Allow func(Step) error
	// Timeout bounds the wait for a frame. Zero means 3 seconds.
	Timeout time.Duration

	want   atomic.Bool
	rec    Recorder
	mu     sync.Mutex
	seq    uint64
	last   Tree
	have   bool
	notify chan struct{}
	act    sync.Mutex
}

// Begin starts recording when an agent waits for a frame.
func (l *Link) Begin(f *ui.Frame) {
	if l.want.Load() {
		l.rec.Reset()
		f.Reporter = &l.rec
	}
}

// End publishes the draw Begin recorded.
func (l *Link) End(f *ui.Frame) {
	if r, ok := f.Reporter.(*Recorder); !ok || r != &l.rec {
		return
	}
	f.Reporter = nil
	t := l.rec.Tree(f)
	l.mu.Lock()
	l.last, l.have = t, true
	if t.Seq >= l.seq {
		l.want.Store(false)
	}
	ch := l.notify
	l.notify = nil
	l.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func (l *Link) timeout() time.Duration {
	if l.Timeout > 0 {
		return l.Timeout
	}
	return 3 * time.Second
}

func (l *Link) post(ev ui.Event) uint64 {
	l.mu.Lock()
	l.seq++
	ev.Agent = l.seq
	l.want.Store(true)
	l.mu.Unlock()
	l.Post(ev)
	return ev.Agent
}

func (l *Link) await(ctx context.Context, seq uint64) (Tree, error) {
	ctx, cancel := context.WithTimeout(ctx, l.timeout())
	defer cancel()
	for {
		l.mu.Lock()
		if l.have && l.last.Seq >= seq {
			t := l.last
			l.mu.Unlock()
			return t, nil
		}
		if l.notify == nil {
			l.notify = make(chan struct{})
		}
		ch := l.notify
		l.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return Tree{}, errors.New("the app did not draw a frame in time: check that it calls Link.Begin and Link.End and draws after an agent event")
		}
	}
}

// Snapshot asks the app for a fresh frame and returns its tree.
func (l *Link) Snapshot(ctx context.Context) (Tree, error) {
	if l.Post == nil {
		return Tree{}, errors.New("the link has no Post")
	}
	return l.await(ctx, l.post(ui.Event{}))
}

// Change is one difference between the tree before and after an act.
type Change struct {
	Ref   string `json:"ref"`
	Field string `json:"field"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
}

// Result is what Act returns: the changes and the tree after the steps.
type Result struct {
	Changes []Change `json:"changes"`
	Tree    Tree     `json:"tree"`
}

// Act runs the steps in order. Each step plans on the tree the step before
// left, so a step can act on a part the one before opened. It stops at the
// first step that fails and returns what ran up to there.
func (l *Link) Act(ctx context.Context, steps []Step) (Result, error) {
	l.act.Lock()
	defer l.act.Unlock()
	before, err := l.Snapshot(ctx)
	if err != nil {
		return Result{}, err
	}
	cur := before
	for i, s := range steps {
		if l.Allow != nil {
			if err := l.Allow(s); err != nil {
				return Result{Changes: Diff(&before, &cur), Tree: cur}, fmt.Errorf("step %d refused: %w", i+1, err)
			}
		}
		evs, err := Plan(&cur, s)
		if err != nil {
			return Result{Changes: Diff(&before, &cur), Tree: cur}, fmt.Errorf("step %d: %w", i+1, err)
		}
		for _, ev := range evs {
			l.post(ev)
		}
		cur, err = l.await(ctx, l.post(ui.Event{}))
		if err != nil {
			return Result{}, err
		}
		if err := check(&cur, s); err != nil {
			return Result{Changes: Diff(&before, &cur), Tree: cur}, fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	return Result{Changes: Diff(&before, &cur), Tree: cur}, nil
}

func check(t *Tree, s Step) error {
	n, _, ok := t.node(s.Ref)
	if !ok {
		return nil
	}
	want := strings.Join(s.Args, " ")
	switch {
	case s.Action == "select" && !strings.HasPrefix(want, "#") && !strings.EqualFold(n.Value, want) && n.Items != nil:
		return fmt.Errorf("%s is on %q, not %q: the app did not move it", s.Ref, n.Value, want)
	case s.Action == "fill" && n.Privacy == ui.Shown && n.Value != want:
		return fmt.Errorf("%s holds %q, not %q: the app did not take the text", s.Ref, n.Value, want)
	}
	return nil
}

// Diff lists what changed from a to b, by ref.
func Diff(a, b *Tree) []Change {
	old := make(map[string]*Part, len(a.Parts))
	for i := range a.Parts {
		old[a.Parts[i].Ref] = &a.Parts[i]
	}
	var out []Change
	for i := range b.Parts {
		p := &b.Parts[i]
		q, ok := old[p.Ref]
		if !ok {
			out = append(out, Change{Ref: p.Ref, Field: "added", To: p.Kind})
			continue
		}
		delete(old, p.Ref)
		if q.Value != p.Value {
			out = append(out, Change{Ref: p.Ref, Field: "value", From: q.Value, To: p.Value})
		}
		if qs, ps := fmt.Sprint(q.State), fmt.Sprint(p.State); qs != ps {
			out = append(out, Change{Ref: p.Ref, Field: "state", From: join(q.State), To: join(p.State)})
		}
	}
	for i := range a.Parts {
		if _, gone := old[a.Parts[i].Ref]; gone {
			out = append(out, Change{Ref: a.Parts[i].Ref, Field: "removed", From: a.Parts[i].Kind})
		}
	}
	return out
}

func join(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}
