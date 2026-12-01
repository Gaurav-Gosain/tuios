package app

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

type gitWatcher struct {
	gen   uint64
	shown bool

	polling, changed atomic.Bool

	seq atomic.Uint64

	mu      sync.Mutex
	dirs    []string
	set     *dirwatch.Set
	stopped bool
}

func (m *OS) gitSectionPolls() bool {
	return m.Client == ClientUnknown || m.gitWatch.polling.Load()
}

func (m *OS) syncGitWatch(shown bool) {
	gw := &m.gitWatch
	if m.Client == ClientUnknown || (gw.gen == m.gitView.gen && gw.shown == shown) {
		return
	}
	gw.gen, gw.shown = m.gitView.gen, shown
	dir := ""
	if shown {
		dir = m.gitView.Dir
	}
	go gw.retarget(dir, gw.seq.Add(1), m.fileWatchChan())
}

func (gw *gitWatcher) retarget(dir string, seq uint64, ch chan struct{}) {
	gw.mu.Lock()
	defer gw.mu.Unlock()
	if gw.stopped || seq != gw.seq.Load() {
		return
	}
	var dirs []string
	if dir != "" {
		dirs, _ = gitstate.WatchDirs(dir)
	}
	if gw.set != nil && slices.Equal(dirs, gw.dirs) {
		return
	}
	if gw.set != nil {
		gw.set.Close()
		gw.set, gw.dirs = nil, nil
	}
	if len(dirs) == 0 {
		gw.polling.Store(false)
		return
	}
	var set *dirwatch.Set
	err := gitWatchFault()
	if err == nil {
		set, err = dirwatch.NewSet(func(string) {
			gw.changed.Store(true)
			dirwatch.Nudge(ch)
		})
	}
	if err == nil {
		for _, d := range dirs {
			if err = set.Add(d); err != nil {
				set.Close()
				break
			}
		}
	}
	if err != nil {
		if !gw.polling.Swap(true) {
			gw.changed.Store(true)
			dirwatch.Nudge(ch)
		}
		return
	}
	gw.polling.Store(false)
	gw.set, gw.dirs = set, dirs
}

var errGitWatchFault = errors.New("git watch failed by test knob")

func gitWatchFault() error {
	path := testknob.String("git_watch_fail")
	if path == "" {
		return nil
	}
	testknob.WaitWhile(path, 10*time.Millisecond, time.Minute)
	return errGitWatchFault
}

func (m *OS) stopGitWatch() {
	gw := &m.gitWatch
	gw.mu.Lock()
	gw.stopped = true
	if gw.set != nil {
		gw.set.Close()
		gw.set = nil
	}
	gw.mu.Unlock()
}

func (m *OS) noteGitStale(msg tea.Msg) {
	switch msg.(type) {
	case fileDirChangedMsg:
		if m.gitWatch.changed.Swap(false) {
			m.gitView.stale = true
			m.gitView.fresh = !m.gitView.Found
		}
	case PTYDataMsg:
		if m.Settings.SidebarGitDirty && m.gitView.Found {
			m.gitView.stale = true
		}
	}
}
