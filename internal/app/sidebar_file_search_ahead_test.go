package app

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type fakeTree struct {
	mu      sync.Mutex
	dirs    map[string]*session.DirListingPayload
	fail    map[string]bool
	asked   map[string]int
	running int
	most    int
	wait    func()
}

func (f *fakeTree) read(dir string) (*session.DirListingPayload, error) {
	f.mu.Lock()
	f.asked[dir]++
	f.running++
	f.most = max(f.most, f.running)
	f.mu.Unlock()
	if f.wait != nil {
		f.wait()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running--
	if f.fail[dir] {
		return nil, errors.New("no answer")
	}
	return f.dirs[dir], nil
}

func newFakeTree(r *rand.Rand, folders, files int) *fakeTree {
	f := &fakeTree{dirs: map[string]*session.DirListingPayload{"/r": {Dir: "/r"}}, fail: map[string]bool{}}
	all := []string{"/r"}
	names := []string{".git", "node_modules", "target"}
	for i := range folders {
		parent := f.dirs[all[r.IntN(len(all))]]
		name := fmt.Sprint("d", i)
		if r.IntN(20) == 0 {
			name = names[r.IntN(len(names))]
		}
		path := filepath.Join(parent.Dir, name)
		if f.dirs[path] != nil {
			continue
		}
		parent.Entries = append(parent.Entries, session.DirEntry{Name: name, IsDir: true})
		f.dirs[path] = &session.DirListingPayload{Dir: path}
		all = append(all, path)
		switch r.IntN(25) {
		case 0:
			f.dirs[path].Err = "No permission to read it."
		case 1:
			f.fail[path] = true
		case 2:
			f.dirs[path].Capped = true
		}
	}
	for i := range files {
		d := f.dirs[all[r.IntN(len(all))]]
		d.Entries = append(d.Entries, session.DirEntry{Name: fmt.Sprint("f", i)})
	}
	return f
}

func (f *fakeTree) scan(ahead int, cancel *atomic.Bool) (fileSearchMsg, *fakeTree) {
	own := &fakeTree{dirs: f.dirs, fail: f.fail, wait: f.wait, asked: map[string]int{}}
	return scanSidebarFiles("/r", "w", own.read, "", 7, cancel, ahead), own
}

// TestFileSearchAheadFindsTheSame: a search that asks for folders ahead gives
// the files of the search that asks one by one, in the same order, and asks
// for a folder at most once.
//
// The ways this can fail, written down first:
//   - an answer is taken for another folder
//   - a folder that cannot be read ends the search, or is not reported
//   - the limits of folders and files give another result
//   - more folders are asked at a time than the limit
func TestFileSearchAheadFindsTheSame(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 1))
	for round := range 200 {
		folders, files := r.IntN(120), r.IntN(200)
		switch round {
		case 0:
			folders, files = 2200, 300
		case 1:
			folders, files = 300, 6000
		case 2:
			folders, files = 0, 0
		}
		f := newFakeTree(r, folders, files)
		if round == 3 {
			f.fail["/r"] = true
		}
		one, _ := f.scan(1, new(atomic.Bool))
		for _, ahead := range []int{2, 7, fileSearchAhead} {
			got, f := f.scan(ahead, new(atomic.Bool))
			if !slices.Equal(got.Paths, one.Paths) || got.Truncated != one.Truncated || got.Err != one.Err || got.Gen != 7 || got.Root != "/r" || got.Origin != "w" {
				t.Fatalf("round %d ahead %d: %d files truncated %v err %q, one by one %d files %v %q", round, ahead, len(got.Paths), got.Truncated, got.Err, len(one.Paths), one.Truncated, one.Err)
			}
			f.mu.Lock()
			for dir, n := range f.asked {
				if n != 1 {
					t.Errorf("round %d ahead %d: %s was asked %d times", round, ahead, dir, n)
				}
			}
			if f.most > ahead {
				t.Errorf("round %d: %d folders asked at a time, the limit is %d", round, f.most, ahead)
			}
			f.mu.Unlock()
		}
	}
}

// TestFileSearchAsksTogether: while no folder is answered, the search has asked
// for as many folders as the limit says, no more and no fewer.
func TestFileSearchAsksTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const folders = 3 * fileSearchAhead
		f := &fakeTree{dirs: map[string]*session.DirListingPayload{"/r": {}}, asked: map[string]int{}}
		for i := range folders {
			f.dirs["/r"].Entries = append(f.dirs["/r"].Entries, session.DirEntry{Name: fmt.Sprint(i), IsDir: true})
			f.dirs[fmt.Sprint("/r/", i)] = &session.DirListingPayload{Entries: []session.DirEntry{{Name: "x"}}}
		}
		answer := make(chan struct{})
		read := func(dir string) (*session.DirListingPayload, error) {
			out, err := f.read(dir)
			if dir != "/r" {
				<-answer
			}
			return out, err
		}
		found := make(chan int, 1)
		go func() {
			found <- len(scanSidebarFiles("/r", "w", read, "", 7, new(atomic.Bool), fileSearchAhead).Paths)
		}()
		synctest.Wait()
		f.mu.Lock()
		if n := len(f.asked) - 1; n != fileSearchAhead {
			t.Errorf("%d folders are asked together, want %d", n, fileSearchAhead)
		}
		f.mu.Unlock()
		close(answer)
		if n := <-found; n != folders {
			t.Errorf("%d files, want %d", n, folders)
		}
	})
}

// TestFileSearchStopsWhenCancelled: a search that is closed asks for no more
// folders than those already on the way.
func TestFileSearchStopsWhenCancelled(t *testing.T) {
	f := newFakeTree(rand.New(rand.NewPCG(1, 1)), 1000, 0)
	cancel := new(atomic.Bool)
	f.wait = func() { cancel.Store(true) }
	_, f = f.scan(fileSearchAhead, cancel)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.asked) > 1+fileSearchAhead {
		t.Errorf("%d folders were asked after the search was closed", len(f.asked))
	}
}
