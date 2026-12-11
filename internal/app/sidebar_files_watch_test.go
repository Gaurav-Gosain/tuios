package app

import "testing"

// TestFileWatchRereadsTheDirOnceItIsWatched holds the gap between the rail's
// listing and the start of its watch. The watch starts on a goroutine of its
// own, and a file made before it starts sends no event, so the rail missed it
// until something else in the directory changed. A watch that starts asks for
// one listing, with no change on disk.
func TestFileWatchRereadsTheDirOnceItIsWatched(t *testing.T) {
	target := fileWatchSpec{dir: t.TempDir()}
	ch := make(chan struct{}, 1)
	fw := &fileWatcher{latest: target}
	fw.retarget(target, ch)
	t.Cleanup(func() {
		if fw.w != nil {
			fw.w.Close()
		}
	})
	if fw.w == nil {
		t.Fatal("the directory is not watched")
	}
	select {
	case <-ch:
	default:
		t.Fatal("ASSERTION: the watch started and asked for no listing, so a file made before it stays off the rail")
	}
	if root, _ := fw.takeDirty(); !root {
		t.Fatal("ASSERTION: the signal does not mark the listed directory to be read again")
	}
}
