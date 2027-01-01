package session

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type countedWrite struct {
	net.Conn
	writes *writesAtOnce
	opened bool
}

type writesAtOnce struct {
	mu        sync.Mutex
	now, most int
	full      int
	start     chan struct{}
}

func (c *countedWrite) Write(p []byte) (int, error) {
	if !c.opened && bytes.Contains(p, []byte(`"mode":"write"`)) {
		c.opened = true
		w := c.writes
		w.mu.Lock()
		w.now++
		w.most = max(w.most, w.now)
		if w.now == w.full {
			w.full = 0
			close(w.start)
		}
		w.mu.Unlock()
		select {
		case <-w.start:
		case <-time.After(5 * time.Second * testDeadlineScale):
		}
	}
	return c.Conn.Write(p)
}

func (c *countedWrite) Close() error {
	if c.opened {
		c.opened = false
		c.writes.mu.Lock()
		c.writes.now--
		c.writes.mu.Unlock()
	}
	return c.Conn.Close()
}

func smallCopies(t *testing.T, n int) (d *Daemon, sp, src, dst string) {
	t.Helper()
	d, sp = startTestDaemon(t)
	d.transfers.dir = realPath(t.TempDir())
	src, dst = realPath(t.TempDir()), realPath(t.TempDir())
	for i := range n {
		if err := os.WriteFile(filepath.Join(src, fmt.Sprintf("f%d", i)), fmt.Appendf(nil, "file %d", i), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return d, sp, src, dst
}

func startCopy(t *testing.T, d *Daemon, src string, dst Endpoint, o transferOptions) *transferJob {
	t.Helper()
	o.Place, o.Conflict = "into", "skip"
	j, err := d.transfers.start(Endpoint{Path: src}, dst, o)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func copyEnds(t *testing.T, j *transferJob, want string) {
	t.Helper()
	eventually(t, j.src.Path+" ends", 20*time.Second, func() bool { return transferEnded(j.getState()) })
	if row := j.row(); row.State != want {
		t.Fatalf("the copy of %s is %s, want %s: %s", j.src.Path, row.State, want, row.Error)
	}
}

// TestSmallCopiesToAMachineRunTogether: many small copies run at the same
// time, and never write to the other machine over more streams than it takes
// from one peer. A large copy that runs beside them keeps its streams.
func TestSmallCopiesToAMachineRunTogether(t *testing.T) {
	for large, want := range map[int]int{0: linkWriteStreamsMax - 1, 4: linkWriteStreamsMax - 4, linkWriteStreamsMax: 1} {
		t.Run(fmt.Sprintf("%d streams in use", large), func(t *testing.T) {
			d, sp, src, dst := smallCopies(t, 40)
			w := &writesAtOnce{full: want, start: make(chan struct{})}
			d.dialFiles = func(context.Context, string, bool) (*hostFiles, error) {
				conn, err := net.Dial("unix", sp)
				if err != nil {
					return nil, err
				}
				c := &countedWrite{Conn: conn, writes: w}
				return &hostFiles{rw: c, br: bufio.NewReader(c)}, nil
			}
			d.transfers.writes.add(large, 0)
			var jobs []*transferJob
			for i := range 40 {
				jobs = append(jobs, startCopy(t, d, filepath.Join(src, fmt.Sprintf("f%d", i)), Endpoint{Host: "build", Path: dst}, transferOptions{}))
			}
			for i, j := range jobs {
				copyEnds(t, j, transferDone)
				if got, err := os.ReadFile(filepath.Join(dst, fmt.Sprintf("f%d", i))); err != nil || string(got) != fmt.Sprintf("file %d", i) {
					t.Errorf("file %d holds %q, %v", i, got, err)
				}
			}
			copyEnds(t, startCopy(t, d, filepath.Join(src, "f0"), Endpoint{Host: "build", Path: dst}, transferOptions{RateLimit: 1 << 30}), transferDone)
			eventually(t, "the streams are given back", 5*time.Second, func() bool {
				d.transfers.writes.mu.Lock()
				defer d.transfers.writes.mu.Unlock()
				return d.transfers.writes.large == large && d.transfers.writes.small == 0
			})
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.most != want {
				t.Errorf("%d files were written at once, want %d", w.most, want)
			}
		})
	}
}

// TestASmallCopyDoesNotWaitForALargeOne: a copy that counts as large waits for
// its turn as queued and can be cancelled there. A small one passes it. Each
// gives back what it took.
func TestASmallCopyDoesNotWaitForALargeOne(t *testing.T) {
	d, _, src, dst := smallCopies(t, 3)
	m := d.transfers
	for range transferMaxRunning {
		m.running <- struct{}{}
	}
	slow := transferOptions{RateLimit: 1 << 20}
	stopped := startCopy(t, d, filepath.Join(src, "f0"), Endpoint{Path: dst}, slow)
	later := startCopy(t, d, filepath.Join(src, "f1"), Endpoint{Path: dst}, slow)
	copyEnds(t, startCopy(t, d, filepath.Join(src, "f2"), Endpoint{Path: dst}, transferOptions{}), transferDone)
	eventually(t, "the large copies wait for a turn", 5*time.Second, func() bool { return len(m.small) == 0 })
	if a, b := stopped.getState(), later.getState(); a != transferQueued || b != transferQueued {
		t.Errorf("the large copies are %s and %s, want queued", a, b)
	}
	m.control(stopped, "cancel")
	copyEnds(t, stopped, transferCancelled)
	for range transferMaxRunning {
		<-m.running
	}
	copyEnds(t, later, transferDone)
	if _, err := os.Stat(filepath.Join(dst, "f0")); !os.IsNotExist(err) {
		t.Errorf("the cancelled copy left a file: %v", err)
	}
	eventually(t, "every turn is given back", 5*time.Second, func() bool {
		m.writes.mu.Lock()
		defer m.writes.mu.Unlock()
		return len(m.small) == 0 && len(m.running) == 0 && m.writes.large == 0 && m.writes.small == 0
	})
}

// TestASmallCopyIsInTheJournalUntilItEnds: the journal keeps the entry that a
// small copy started with, and a daemon that starts again finishes the copy
// from it. A large copy still writes its progress there.
func TestASmallCopyIsInTheJournalUntilItEnds(t *testing.T) {
	d, _, src, dst := smallCopies(t, 2)
	m := d.transfers
	var mu sync.Mutex
	seen := map[string][]string{}
	kept := realPath(t.TempDir())
	m.changed = func(row TransferRow) {
		data, err := os.ReadFile(filepath.Join(m.dir, row.ID+".json"))
		state := "gone"
		if err == nil {
			_, rest, _ := strings.Cut(string(data), `"state":"`)
			state, _, _ = strings.Cut(rest, `"`)
		}
		mu.Lock()
		defer mu.Unlock()
		if said := row.State + "=" + state; len(seen[row.Name]) == 0 || seen[row.Name][len(seen[row.Name])-1] != said {
			seen[row.Name] = append(seen[row.Name], said)
		}
		if row.Name == "f0" && row.State == transferVerifying {
			_ = os.WriteFile(filepath.Join(kept, row.ID+".json"), data, 0o600)
		}
	}
	copyEnds(t, startCopy(t, d, filepath.Join(src, "f0"), Endpoint{Path: dst}, transferOptions{}), transferDone)
	copyEnds(t, startCopy(t, d, filepath.Join(src, "f1"), Endpoint{Path: dst}, transferOptions{RateLimit: 1 << 30}), transferDone)
	eventually(t, "both ends are told", 5*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.HasSuffix(strings.Join(seen["f0"], " "), "done=gone") && strings.HasSuffix(strings.Join(seen["f1"], " "), "done=gone")
	})
	for name, want := range map[string]string{
		"f0": "queued=queued running=queued verifying=queued running=queued done=gone",
		"f1": "queued=queued running=running verifying=verifying running=running done=gone",
	} {
		if got := strings.Join(seen[name], " "); got != want {
			t.Errorf("the journal of %s said %q, want %q", name, got, want)
		}
	}
	if err := os.Remove(filepath.Join(dst, "f0")); err != nil {
		t.Fatal(err)
	}
	again := newTransferManager(d, time.Minute)
	again.dir = kept
	again.parts = m.parts
	again.load()
	eventually(t, "the copy goes on after a restart", 20*time.Second, func() bool {
		got, err := os.ReadFile(filepath.Join(dst, "f0"))
		return err == nil && string(got) == "file 0"
	})
}
