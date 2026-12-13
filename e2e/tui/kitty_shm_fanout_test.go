package tuie2e

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

type readingHost struct {
	*kittyHost
	mu      sync.Mutex
	pending []byte
	read    int
	missing int
	inline  int
}

func newReadingHost() *readingHost {
	return &readingHost{kittyHost: newKittyHost()}
}

func (h *readingHost) Write(p []byte) (int, error) {
	h.mu.Lock()
	h.pending = append(h.pending, p...)
	for {
		start := bytes.Index(h.pending, []byte("\x1b_G"))
		if start < 0 {
			h.pending = h.pending[:0]
			break
		}
		end := bytes.Index(h.pending[start:], []byte("\x1b\\"))
		if end < 0 {
			h.pending = append(h.pending[:0], h.pending[start:]...)
			break
		}
		h.take(h.pending[start+3 : start+end])
		h.pending = h.pending[start+end+2:]
	}
	h.mu.Unlock()
	return h.kittyHost.Write(p)
}

func (h *readingHost) take(body []byte) {
	keys, payload, _ := bytes.Cut(body, []byte{';'})
	k := "," + string(keys) + ","
	if !strings.Contains(k, ",a=T,") && !strings.Contains(k, ",a=t,") {
		return
	}
	switch {
	case strings.Contains(k, ",t=s,"):
		name, err := base64.StdEncoding.DecodeString(string(payload))
		if err != nil {
			return
		}
		path := "/dev/shm/" + strings.TrimPrefix(string(name), "/")
		if _, err := os.ReadFile(path); err != nil {
			h.missing++
			return
		}
		_ = os.Remove(path)
		h.read++
	case !strings.Contains(k, ",t="), strings.Contains(k, ",t=d,"):
		if strings.Contains(k, ",i=") && len(payload) > 0 {
			h.inline++
		}
	}
}

func (h *readingHost) counts() (read, missing, inline int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.read, h.missing, h.inline
}

// TestKittySharedMemoryReachesEveryClient attaches two clients to one session
// and streams shared memory frames in its pane. Each client's host terminal
// reads every object it is handed and then deletes it, as kitty does. Both
// clients must get the frames, and no host may be handed an object that is
// already gone.
//
// Negative control: with the fan-out in PTY.broadcast cut, both clients get
// the same object name. The first host to read it deletes it, so the other
// client either cannot read it or hands its host a name that is gone, and the
// test fails on the second client's counts.
func TestKittySharedMemoryReachesEveryClient(t *testing.T) {
	requireDevShm(t)
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "e2e-shm-fanout"
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create session: %v: %s", err, out)
	}

	attach := func(h *readingHost) *tuitest.Terminal {
		term, _ := startInLogged(t, base, startOpts{
			cols: 120, rows: 40,
			args: []string{"attach", sess},
			env:  []string{"TUIOS_SIXEL_GRAPHICS=0"},
			out:  h,
		})
		h.answerProbe(t, term)
		if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
			t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
		}
		return term
	}
	hosts := []*readingHost{newReadingHost(), newReadingHost()}
	first := attach(hosts[0])
	second := attach(hosts[1])

	runInShell(t, first, "echo IMAG\"\"EPANE", "IMAGEPANE", shellTimeout)
	const frames = 90
	names := runShmStream(t, first, frames, 30, 0, "vary")
	hosts[0].after(t, first)
	hosts[1].after(t, second)

	dir := artifactDir(t)
	for i, term := range []*tuitest.Terminal{first, second} {
		saveArtifact(t, term, dir, fmt.Sprintf("client-%d", i+1))
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("client-%d-host.bin", i+1)), hosts[i].bytes(), 0o644)
	}
	for i, h := range hosts {
		read, missing, inline := h.counts()
		t.Logf("client %d: %d of %d frames read from shared memory, %d already gone, %d inline", i+1, read, len(names), missing, inline)
		if missing > 0 {
			t.Errorf("client %d handed its host %d shared memory names that another reader had already deleted", i+1, missing)
		}
		if read+inline < len(names)/2 {
			t.Errorf("client %d showed %d of %d frames", i+1, read+inline, len(names))
		}
	}
	left, _ := filepath.Glob(filepath.Join("/dev/shm", standInShmPrefix(t)+"*"))
	if len(left) > 0 {
		t.Errorf("%d objects or links are still in /dev/shm after the stream: %v", len(left), left)
	}
}
