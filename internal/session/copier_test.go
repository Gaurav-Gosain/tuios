package session

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

type flakyLink struct {
	sp    string
	mu    sync.Mutex
	down  bool
	cutAt int
	moved int
	conns []net.Conn
	pace  time.Duration
}

type flakyConn struct {
	net.Conn
	l *flakyLink
}

func (l *flakyLink) dial(ctx context.Context, host string, bulk bool) (net.Conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if host != "far" || l.down {
		return nil, errors.New("the link is down")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", LinkSocketPath(l.sp))
	if err != nil {
		return nil, err
	}
	l.conns = append(l.conns, conn)
	return &flakyConn{conn, l}, nil
}

func (l *flakyLink) count(n int) {
	l.mu.Lock()
	l.moved += n
	pace := l.pace
	if l.cutAt > 0 && l.moved >= l.cutAt {
		l.down, l.cutAt = true, 0
		for _, c := range l.conns {
			_ = c.Close()
		}
	}
	l.mu.Unlock()
	if n > 32<<10 {
		time.Sleep(pace)
	}
}

func (c *flakyConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.l.count(n)
	return n, err
}

func (c *flakyConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.l.count(n)
	return n, err
}

func (l *flakyLink) set(down bool, cutAt int) {
	l.mu.Lock()
	l.down, l.cutAt, l.moved = down, cutAt, 0
	l.mu.Unlock()
}

func copierRig(t *testing.T) (l *flakyLink, home, mine string, start func() *Copier) {
	home, mine = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DOWNLOAD_DIR", filepath.Join(home, "Downloads"))
	resetDenyKeysCache(t)
	_, sp := startTestDaemon(t)
	l = &flakyLink{sp: sp}
	journal := filepath.Join(mine, "journal")
	if err := os.MkdirAll(journal, 0o700); err != nil {
		t.Fatal(err)
	}
	return l, home, mine, func() *Copier {
		c := NewCopier(CopierOptions{Dir: journal, Dial: l.dial})
		t.Cleanup(c.Close)
		return c
	}
}

func copyState(t *testing.T, c *Copier, id string, want ...string) TransferRow {
	t.Helper()
	var last TransferRow
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		for _, r := range c.Copies() {
			if r.ID == id {
				last = r
				if slices.Contains(want, r.State) {
					return r
				}
			}
		}
	}
	t.Fatalf("the copy never came to %v: %+v", want, last)
	return last
}

func randomFile(t *testing.T, path string, n int) []byte {
	t.Helper()
	data := make([]byte, n)
	_, _ = rand.Read(data)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func mustHold(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("ASSERTION: %s holds %d bytes that are not the %d of the original", path, len(got), len(want))
	}
}

// TestCopierGoesOnAfterALostLink sends a file to a machine and fetches one,
// and cuts the link in the middle of each.
//
// The ways this can fail, written down first:
//   - the copy starts again at the first byte, so a large file never arrives
//     over a poor link;
//   - the copy fails and does not wait for the machine;
//   - the file that arrives is not the file that was sent.
func TestCopierGoesOnAfterALostLink(t *testing.T) {
	l, home, mine, start := copierRig(t)
	c := start()
	up := filepath.Join(mine, "film.bin")
	data := randomFile(t, up, 12<<20)

	l.set(false, 6<<20)
	row, err := c.Start(Endpoint{Path: up}, Endpoint{Host: "far"}, CopyOptions{Conflict: "keep-both"})
	if err != nil {
		t.Fatal(err)
	}
	copyState(t, c, row.ID, "waiting")
	l.set(false, 0)
	if err := c.Resume(row.ID); err != nil {
		t.Fatal(err)
	}
	row = copyState(t, c, row.ID, "done", "failed")
	if row.State != "done" || row.ResumedFrom == 0 || !row.Verified {
		t.Fatalf("ASSERTION: the upload did not go on from where it stopped: %+v", row)
	}
	there := filepath.Join(home, "Downloads", "film.bin")
	mustHold(t, there, data)

	back := filepath.Join(mine, "back.bin")
	l.set(false, 6<<20)
	row, err = c.Start(Endpoint{Host: "far", Path: there}, Endpoint{Path: back}, CopyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	copyState(t, c, row.ID, "waiting")
	l.set(false, 0)
	_ = c.Resume(row.ID)
	if row = copyState(t, c, row.ID, "done", "failed"); row.State != "done" || row.ResumedFrom == 0 {
		t.Fatalf("ASSERTION: the download did not go on from where it stopped: %+v", row)
	}
	mustHold(t, back, data)
}

// TestCopierPausesAndSurvivesARestart pauses a copy, ends the app and starts
// it again.
//
// The ways this can fail, written down first:
//   - a pause does not stop the bytes;
//   - the new app does not know the copy, or starts it without being asked;
//   - Cancel leaves a part file on the machine.
func TestCopierPausesAndSurvivesARestart(t *testing.T) {
	l, home, mine, start := copierRig(t)
	l.pace = 10 * time.Millisecond
	c := start()
	up := filepath.Join(mine, "log.bin")
	data := randomFile(t, up, 24<<20)
	row, err := c.Start(Endpoint{Path: up}, Endpoint{Host: "far"}, CopyOptions{Move: true})
	if err != nil {
		t.Fatal(err)
	}
	for r := row; r.Done < 2<<20; r = copyState(t, c, row.ID, "running", "queued") {
		time.Sleep(2 * time.Millisecond)
	}
	_ = c.Pause(row.ID)
	copyState(t, c, row.ID, "paused")
	record := filepath.Join(mine, "journal", row.ID+".json")
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if data, _ := os.ReadFile(record); bytes.Contains(data, []byte(`"state":"paused"`)) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("ASSERTION: the journal never held the pause")
		}
	}
	c.Close()

	c = start()
	copyState(t, c, row.ID, "paused")
	time.Sleep(100 * time.Millisecond)
	copyState(t, c, row.ID, "paused")
	_ = c.Resume(row.ID)
	if r := copyState(t, c, row.ID, "done", "failed"); r.State != "done" || r.ResumedFrom == 0 {
		t.Fatalf("ASSERTION: the copy did not go on after the restart: %+v", r)
	}
	dir := filepath.Join(home, "Downloads")
	mustHold(t, filepath.Join(dir, "log.bin"), data)
	if _, err := os.Stat(up); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ASSERTION: a move left the original: %v", err)
	}

	randomFile(t, up, 24<<20)
	row, err = c.Start(Endpoint{Path: up}, Endpoint{Host: "far", Path: "~/Downloads/other.bin"}, CopyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for r := row; r.Done < 2<<20; r = copyState(t, c, row.ID, "running", "queued") {
		time.Sleep(2 * time.Millisecond)
	}
	_ = c.Cancel(row.ID)
	copyState(t, c, row.ID, "cancelled")
	left, _ := os.ReadDir(dir)
	if len(left) != 1 {
		t.Fatalf("ASSERTION: Cancel left %v in the folder", left)
	}
	c.Clear("")
	if rows := c.Copies(); len(rows) != 0 {
		t.Fatalf("ASSERTION: Clear left %+v", rows)
	}
}

// TestCopierKeepsToTheRulesOfTheMachine copies where the machine does not let
// a linked device write, reads a key, and sends a file that is there.
//
// The ways this can fail, written down first:
//   - the copy lands in a hidden folder;
//   - the copy waits for ever in place of saying that the machine refused it;
//   - a file that is there and differs is replaced without a question.
func TestCopierKeepsToTheRulesOfTheMachine(t *testing.T) {
	_, home, mine, start := copierRig(t)
	c := start()
	note := filepath.Join(mine, "note.txt")
	if err := os.WriteFile(note, []byte("new words"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_ed25519"), []byte("dummy"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, e := range [][2]Endpoint{
		{{Path: note}, {Host: "far", Path: "~/.config/note.txt"}},
		{{Host: "far", Path: "~/.ssh/id_ed25519"}, {Path: filepath.Join(mine, "key")}},
	} {
		row, err := c.Start(e[0], e[1], CopyOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if row = copyState(t, c, row.ID, "done", "failed", "waiting"); row.State != "failed" || row.Code != ErrVerbForbidden {
			t.Fatalf("ASSERTION: %v to %v was not refused: %+v", e[0], e[1], row)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "note.txt")); err == nil {
		t.Fatal("ASSERTION: the copy landed in a hidden folder")
	}

	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	there := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(there, []byte("old words"), 0o600); err != nil {
		t.Fatal(err)
	}
	row, err := c.Start(Endpoint{Path: note}, Endpoint{Host: "far"}, CopyOptions{Conflict: "ask", Label: "from tablet"})
	if err != nil {
		t.Fatal(err)
	}
	copyState(t, c, row.ID, "conflict")
	mustHold(t, there, []byte("old words"))
	_ = c.Answer(row.ID, "keep-both")
	row = copyState(t, c, row.ID, "done", "failed")
	mustHold(t, there, []byte("old words"))
	mustHold(t, filepath.Join(dir, "note (from tablet).txt"), []byte("new words"))
}

func TestCopierThroughLinkedFolder(t *testing.T) {
	_, home, mine, start := copierRig(t)
	c := start()
	disk := filepath.Join(home, "Downloads", "disk")
	if err := os.MkdirAll(disk, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("disk", filepath.Join(home, "Downloads", "dev")); err != nil {
		t.Fatal(err)
	}
	src, back := filepath.Join(mine, "note"), filepath.Join(mine, "back")
	want := randomFile(t, src, 4096)
	far := Endpoint{Host: "far", Path: "~/Downloads/dev/note"}
	for _, ends := range [][2]Endpoint{{{Path: src}, far}, {far, {Path: back}}} {
		row, err := c.Start(ends[0], ends[1], CopyOptions{Conflict: "ask"})
		if err != nil {
			t.Fatal(err)
		}
		if r := copyState(t, c, row.ID, "done", "failed"); r.State != "done" {
			t.Fatal(r.Error)
		}
	}
	mustHold(t, filepath.Join(disk, "note"), want)
	mustHold(t, back, want)
}
