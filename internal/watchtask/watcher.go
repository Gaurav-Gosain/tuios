package watchtask

import (
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Settle is how long the files must be quiet before a change runs the task.
// A save, a git checkout or a formatter over the tree is many events, and the
// task runs once for all of them.
const Settle = 200 * time.Millisecond

const settleMax = 2 * time.Second

const maxPending = 4096

type watcher struct {
	root     string
	patterns []string
	ig       *ignored
	fs       *fsnotify.Watcher
	changed  chan struct{}
	stop     chan struct{}
	done     chan struct{}
	dirs     int
}

func watchTree(root string, patterns []string) (*watcher, error) {
	f, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &watcher{root: root, patterns: patterns, ig: readIgnored(root), fs: f,
		changed: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
	w.addTree(root)
	go w.run()
	return w, nil
}

func (w *watcher) addTree(dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if rel, ok := relSlash(w.root, p); ok && rel != "." && w.ig.skip(rel) {
			return filepath.SkipDir
		}
		if w.fs.Add(p) == nil {
			w.dirs++
		}
		return nil
	})
}

func (w *watcher) run() {
	defer close(w.done)
	pending := map[string]bool{}
	var settle, limit <-chan time.Time
	var timer, longest *time.Timer
	for {
		select {
		case <-w.stop:
			return
		case ev, ok := <-w.fs.Events:
			if !ok {
				return
			}
			rel, keep := w.accept(ev)
			if !keep {
				continue
			}
			if len(pending) < maxPending {
				pending[rel] = true
			}
			if timer == nil {
				timer, longest = time.NewTimer(Settle), time.NewTimer(settleMax)
				settle, limit = timer.C, longest.C
			} else {
				timer.Reset(Settle)
			}
		case <-w.fs.Errors:
		case <-settle:
			w.flush(pending)
			timer, settle = nil, nil
			longest.Stop()
			longest, limit = nil, nil
		case <-limit:
			w.flush(pending)
			timer.Stop()
			timer, settle = nil, nil
			longest, limit = nil, nil
		}
	}
}

func (w *watcher) accept(ev fsnotify.Event) (string, bool) {
	if ev.Op == fsnotify.Chmod {
		return "", false
	}
	rel, ok := relSlash(w.root, ev.Name)
	if !ok || rel == "." || w.ig.skip(rel) {
		return "", false
	}
	if ev.Op.Has(fsnotify.Create) {
		if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
			w.addTree(ev.Name)
			return "", false
		}
	}
	return rel, MatchAny(w.patterns, rel)
}

func (w *watcher) flush(pending map[string]bool) {
	rels := make([]string, 0, len(pending))
	for r := range pending {
		rels = append(rels, r)
	}
	clear(pending)
	if len(rels) < maxPending {
		rels = w.ig.filter(rels)
	}
	if len(rels) == 0 {
		return
	}
	select {
	case w.changed <- struct{}{}:
	default:
	}
}

func (w *watcher) close() {
	close(w.stop)
	_ = w.fs.Close()
	<-w.done
}
