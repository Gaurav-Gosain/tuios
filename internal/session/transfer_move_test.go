package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"net"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type moveSource struct {
	paths map[string]bool
	fail  map[string]string
	holds map[string]string
	cut   string
	order []string
	dials int
	reads atomic.Int64
	wg    sync.WaitGroup
}

func (f *moveSource) remove(p, hold string) string {
	switch {
	case f.fail[p] != "":
		return f.fail[p]
	case f.holds[p] != hold && f.holds[p] != "":
		return ErrVerbHeld
	case !f.paths[p]:
		return ErrVerbNoFile
	}
	for q := range f.paths {
		if strings.HasPrefix(q, p+"/") {
			return ErrVerbInternal
		}
	}
	delete(f.paths, p)
	f.order = append(f.order, p)
	return ""
}

func (f *moveSource) dial(context.Context, string, bool) (*hostFiles, error) {
	f.dials++
	near, far := net.Pipe()
	f.wg.Go(func() {
		defer func() { _ = far.Close() }()
		br := bufio.NewReader(far)
		for {
			if br.Buffered() == 0 {
				f.reads.Add(1)
			}
			line, err := br.ReadBytes('\n')
			if err != nil {
				return
			}
			var req struct {
				Verb   string
				Params struct {
					Path, Hold string
					Recursive  bool
				}
			}
			if json.Unmarshal(line, &req) != nil || req.Verb != "file-remove" || req.Params.Recursive {
				return
			}
			if req.Params.Path == f.cut {
				f.cut = ""
				return
			}
			answer := "{\"result\":{}}\n"
			if code := f.remove(req.Params.Path, req.Params.Hold); code != "" {
				answer = fmt.Sprintf("{\"error\":{\"code\":%q,\"message\":\"no\"}}\n", code)
			}
			if _, err := far.Write([]byte(answer)); err != nil {
				return
			}
		}
	})
	return &hostFiles{rw: near, br: bufio.NewReaderSize(near, 256<<10)}, nil
}

func (f *moveSource) end(hold string) fileEnd {
	d := new(Daemon)
	d.dialFiles = f.dial
	return fileEnd{d: d, host: "far", hold: hold}
}

func removeOneByOne(ctx context.Context, src fileEnd, root string, entries []WalkEntry) (bool, error) {
	kept := func(err error) bool {
		var ve *VerbCallError
		return err != nil && !errors.Is(err, fs.ErrNotExist) && (!errors.As(err, &ve) || ve.Code != ErrVerbNoFile)
	}
	for _, e := range entries {
		if !e.Dir {
			if err := src.remove(ctx, joinRemote(root, e.Rel), false); kept(err) {
				return false, err
			}
		}
	}
	left := false
	for _, e := range slices.Backward(entries) {
		if e.Dir && kept(src.remove(ctx, joinRemote(root, e.Rel), false)) {
			left = true
		}
	}
	return kept(src.remove(ctx, root, false)) || left, nil
}

func moveSourceOf(rng *rand.Rand, files int) (*moveSource, []WalkEntry) {
	f := &moveSource{paths: map[string]bool{"/src": true}, fail: map[string]string{}, holds: map[string]string{}}
	var entries []WalkEntry
	dirs := []string{""}
	for i := range files {
		if rng.IntN(5) == 0 {
			d := path.Join(dirs[rng.IntN(len(dirs))], fmt.Sprint("d", i))
			dirs = append(dirs, d)
			entries = append(entries, WalkEntry{Rel: d, Dir: true})
			f.paths["/src/"+d] = true
		}
		rel := path.Join(dirs[rng.IntN(len(dirs))], fmt.Sprint("f", i))
		entries = append(entries, WalkEntry{Rel: rel})
		f.paths["/src/"+rel] = true
	}
	return f, entries
}

func codeOf(err error) string {
	var ve *VerbCallError
	if errors.As(err, &ve) {
		return ve.Code
	}
	if err != nil {
		return "link"
	}
	return ""
}

// TestAMoveRemovesLikeOneByOne compares both ways to remove a source, with
// files that are gone, held, refused or new, and with a link that is cut.
//
// The ways this can fail, written down first:
//   - a folder is asked for before the files in it, so it stays
//   - an error on a file does not stop the move, so it says it is done
//   - a file that the copy did not carry goes away
//   - the hold is not sent, so a held file stops a move that owns it
func TestAMoveRemovesLikeOneByOne(t *testing.T) {
	for seed := range uint64(100) {
		build := func() (*moveSource, []WalkEntry) {
			rng := rand.New(rand.NewPCG(seed, 9))
			f, entries := moveSourceOf(rng, rng.IntN(600))
			any := func() string {
				if len(entries) == 0 {
					return "/src"
				}
				return "/src/" + entries[rng.IntN(len(entries))].Rel
			}
			if rng.IntN(3) == 0 {
				delete(f.paths, any())
			}
			if rng.IntN(3) == 0 {
				f.paths[any()+"-new"] = true
			}
			if rng.IntN(4) == 0 {
				f.fail[any()] = ErrVerbForbidden
			}
			if rng.IntN(3) == 0 {
				f.holds[any()] = []string{"mine", "other"}[rng.IntN(2)]
			}
			if rng.IntN(4) == 0 {
				f.cut = any()
			}
			return f, entries
		}
		old, entries := build()
		wantLeft, wantErr := removeOneByOne(t.Context(), old.end("mine"), "/src", entries)
		now, _ := build()
		left, err := removeMoved(t.Context(), now.end("mine"), "/src", entries)
		old.wg.Wait()
		now.wg.Wait()
		if left != wantLeft || codeOf(err) != codeOf(wantErr) {
			t.Fatalf("seed %d: left %v, error %v, want %v, %v", seed, left, err, wantLeft, wantErr)
		}
		if len(now.order) < len(old.order) || !slices.Equal(now.order[:len(old.order)], old.order) {
			t.Fatalf("seed %d: the order of the removals changed", seed)
		}
		if err == nil && len(now.order) != len(old.order) {
			t.Fatalf("seed %d: %d removals, want %d", seed, len(now.order), len(old.order))
		}
		if extra := len(now.order) - len(old.order); extra >= removeBatch {
			t.Fatalf("seed %d: %d removals after the error", seed, extra)
		}
		for p := range old.paths {
			if strings.HasSuffix(p, "-new") && !now.paths[p] {
				t.Fatalf("seed %d: %s was not copied, and it is gone", seed, p)
			}
		}
	}
}

// TestAMoveOfManyFilesAsksInGroups counts the times that the far machine
// waits for the next request. A call for each file waits once for each.
func TestAMoveOfManyFilesAsksInGroups(t *testing.T) {
	f, entries := moveSourceOf(rand.New(rand.NewPCG(4, 4)), 2000)
	if left, err := removeMoved(t.Context(), f.end(""), "/src", entries); left || err != nil || len(f.paths) != 0 {
		t.Fatalf("left %v, error %v, %d paths stay", left, err, len(f.paths))
	}
	if reads := f.reads.Load(); f.dials > 2 || reads > 150 {
		t.Errorf("ASSERTION: %d connections and %d waits for %d paths", f.dials, reads, len(entries)+1)
	}
}

// TestAMoveStopsWithItsCopy cancels a move whose far machine does not answer.
func TestAMoveStopsWithItsCopy(t *testing.T) {
	d := new(Daemon)
	d.dialFiles = func(context.Context, string, bool) (*hostFiles, error) {
		near, far := net.Pipe()
		t.Cleanup(func() { _ = far.Close() })
		return &hostFiles{rw: near, br: bufio.NewReader(near)}, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	start := time.Now()
	_, err := removeMoved(ctx, fileEnd{d: d, host: "far"}, "/src", []WalkEntry{{Rel: "a"}, {Rel: "b"}})
	if took := time.Since(start); !errors.Is(err, context.Canceled) || took > 15*time.Second {
		t.Fatalf("ASSERTION: a cancelled move ended after %v with %v", took, err)
	}
}
