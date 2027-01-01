package tuie2e

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type fakeFar struct {
	t    *testing.T
	ln   net.Listener
	mu   sync.Mutex
	seen []string
}

type fakeReply struct {
	result   any
	code     string
	takeover func(c net.Conn)
}

func startFakeFar(t *testing.T, remote string, handle func(verb string, params map[string]any) fakeReply) *fakeFar {
	t.Helper()
	dir := filepath.Join(xdgDir(remote, "XDG_RUNTIME_DIR"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(dir, "tuios.sock"))
	if err != nil {
		t.Fatalf("listen as build's daemon: %v", err)
	}
	f := &fakeFar{t: t, ln: ln}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c, handle)
		}
	}()
	return f
}

func (f *fakeFar) serve(c net.Conn, handle func(string, map[string]any) fakeReply) {
	defer func() { _ = c.Close() }()
	br := bufio.NewReader(c)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Verb   string          `json:"verb"`
			Params map[string]any  `json:"params"`
		}
		if json.Unmarshal(line, &req) != nil {
			return
		}
		f.mu.Lock()
		f.seen = append(f.seen, req.Verb)
		f.mu.Unlock()
		var r fakeReply
		if req.Verb == "hello" {
			r.result = map[string]any{"type": "hello", "protocol": 1, "min_protocol": 1, "daemon_version": "dev", "sessions": 0}
		} else {
			r = handle(req.Verb, req.Params)
		}
		resp := map[string]any{"id": req.ID}
		if r.code != "" {
			resp["error"] = map[string]any{"code": r.code, "message": "the fake far daemon does not do " + req.Verb}
		} else {
			resp["result"] = r.result
		}
		out, _ := json.Marshal(resp)
		if _, err := c.Write(append(out, '\n')); err != nil {
			return
		}
		if r.takeover != nil {
			r.takeover(c)
			return
		}
	}
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func hubWithFakeFar(t *testing.T, base, remote string) {
	t.Helper()
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	killDaemon(t, base)
	if out, err := tuiosCLIEnv(t, base, []string{"TUIOS_SSH=" + ssh}, "new", "home", "--detach"); err != nil {
		t.Fatalf("start the hub daemon: %v\n%s", err, out)
	}
	waitForHostListing(t, base, func(s string) bool {
		return strings.Contains(s, "build") && strings.Contains(s, "up")
	}, "the hub never reported build up")
}

func waitTransferEnd(t *testing.T, base, id string, within time.Duration) transferRow {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		r := transferNow(t, base, id)
		switch r.State {
		case "done", "failed", "cancelled":
			return r
		}
		if time.Now().After(deadline) {
			return r
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestAFolderFromAHostCannotLandOutsideItsDestination copies a folder from a
// far machine that lies: its walk names files "../../escaped.txt" and
// "sub/../../../escaped-too.txt". Every byte must stay inside the folder the
// person chose, and the copy must fail and say why.
func TestAFolderFromAHostCannotLandOutsideItsDestination(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	payload := []byte("written by the far machine\n")
	evil := []string{"../../escaped.txt", "sub/../../../escaped-too.txt"}
	startFakeFar(t, remote, func(verb string, p map[string]any) fakeReply {
		path, _ := p["path"].(string)
		switch verb {
		case "file-stat":
			if path == "/far/folder" && p["part"] == nil {
				return fakeReply{result: map[string]any{"path": path, "exists": true, "size": 4096, "info": map[string]any{"name": "folder", "path": path, "kind": "dir", "perm": 0o755}}}
			}
			return fakeReply{result: map[string]any{"path": path, "exists": false, "size": 0}}
		case "file-walk":
			entries := []map[string]any{{"rel": "sub", "dir": true}}
			for _, rel := range evil {
				entries = append(entries, map[string]any{"rel": rel, "size": len(payload), "perm": 0o644})
			}
			return fakeReply{result: map[string]any{"path": path, "entries": entries, "bytes": len(payload) * len(evil)}}
		case "file-hash":
			return fakeReply{result: map[string]any{"path": path, "sha256": shaHex(payload), "bytes": len(payload)}}
		case "open-file-stream":
			return fakeReply{
				result:   map[string]any{"path": path, "mode": "read", "size": len(payload), "offset": 0},
				takeover: func(c net.Conn) { _, _ = c.Write(payload) },
			}
		}
		return fakeReply{code: "unknown_verb"}
	})
	hubWithFakeFar(t, base, remote)

	dest := filepath.Join(base, "downloads", "deep", "folder")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	var row transferRow
	dialFileVerbs(t, base).must("transfer-start", map[string]any{
		"src": map[string]any{"host": "build", "path": "/far/folder"},
		"dst": map[string]any{"path": dest},
	}, &row)
	row = waitTransferEnd(t, base, row.ID, 30*time.Second)

	var escaped []string
	_ = filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasPrefix(d.Name(), "escaped") {
			escaped = append(escaped, p)
		}
		return nil
	})
	saveTransferArtifact(t, "folder-traversal", map[string]any{"row": row, "escaped": escaped})
	for _, p := range escaped {
		if !strings.HasPrefix(p, dest+string(filepath.Separator)) {
			t.Errorf("ASSERTION: the far machine wrote %s, outside %s", p, dest)
		}
	}
	if row.State != "failed" || !strings.Contains(row.Error, "outside") {
		t.Fatalf("ASSERTION: the copy of a folder with names that leave it ended %s (%s %s), want failed with a reason", row.State, row.Code, row.Error)
	}
}

func (c *fileVerbConn) callWithin(d time.Duration, verb string, params any) (json.RawMessage, error) {
	c.id++
	line, _ := json.Marshal(map[string]any{"id": c.id, "verb": verb, "params": params})
	_ = c.conn.SetDeadline(time.Now().Add(d))
	if _, err := c.conn.Write(append(line, '\n')); err != nil {
		return nil, err
	}
	reply, err := c.br.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result json.RawMessage `json:"result"`
		Error  *verbFailure    `json:"error"`
	}
	if err := json.Unmarshal(reply, &resp); err != nil {
		return nil, err
	}
	if resp.Error != nil {
		return resp.Result, resp.Error
	}
	return resp.Result, nil
}

// TestFileVerbsOnAPipeAndADevice asks the file verbs about two things a
// folder can hold that are not an ordinary file: a named pipe, which blocks
// whoever opens it to read, and /dev/zero, which never ends. Every verb must
// answer at once.
func TestFileVerbsOnAPipeAndADevice(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "home", "--detach"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	pipe := filepath.Join(base, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	type probe struct {
		Verb   string         `json:"verb"`
		Params map[string]any `json:"params"`
		Ms     int64          `json:"ms"`
		Answer string         `json:"answer"`
	}
	var probes []probe
	for _, p := range []probe{
		{Verb: "file-read", Params: map[string]any{"path": pipe}},
		{Verb: "file-hash", Params: map[string]any{"path": pipe}},
		{Verb: "open-file-stream", Params: map[string]any{"path": pipe}},
		{Verb: "file-hash", Params: map[string]any{"path": "/dev/zero"}},
		{Verb: "file-read", Params: map[string]any{"path": "/dev/zero"}},
	} {
		c := dialFileVerbs(t, base)
		start := time.Now()
		raw, err := c.callWithin(5*time.Second, p.Verb, p.Params)
		p.Ms = time.Since(start).Milliseconds()
		p.Answer = string(raw)
		if err != nil {
			p.Answer = err.Error()
		}
		probes = append(probes, p)
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Errorf("ASSERTION: %s on %v did not answer in 5 s", p.Verb, p.Params["path"])
		}
	}

	saveTransferArtifact(t, "file-verbs-not-a-file", map[string]any{"probes": probes})
}

// TestATransferStoppedWhileQueuedStaysStopped fills the three running slots
// with copies over a slow link, then cancels a fourth copy and pauses a
// fifth while they wait for a slot. When the slots free, neither may run:
// the cancelled one stays cancelled and the paused one paused, and neither
// file arrives.
func TestATransferStoppedWhileQueuedStaysStopped(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	hubWithFileHost(t, base, remote, writeSlowFakeSSH(t, base, remote, 1<<20, 256<<10))

	c := dialFileVerbs(t, base)
	start := func(name string, size int) transferRow {
		src := filepath.Join(remote, name)
		randomFile(t, src, size)
		var row transferRow
		c.must("transfer-start", map[string]any{
			"src": map[string]any{"host": "build", "path": src},
			"dst": map[string]any{"path": filepath.Join(base, name)},
		}, &row)
		return row
	}
	var running []transferRow
	for i := range 3 {
		running = append(running, start(fmt.Sprintf("busy%d.bin", i), 16<<20))
	}
	cancelled := start("cancelled.bin", 64<<10)
	paused := start("paused.bin", 64<<10)
	if r := transferNow(t, base, cancelled.ID); r.State != "queued" {
		t.Fatalf("the fourth copy is %s, want queued behind three", r.State)
	}
	c.must("transfer-cancel", map[string]any{"id": cancelled.ID}, nil)
	c.must("transfer-pause", map[string]any{"id": paused.ID}, nil)
	for _, r := range running {
		c.must("transfer-cancel", map[string]any{"id": r.ID}, nil)
	}
	time.Sleep(4 * time.Second)

	rc, rp := transferNow(t, base, cancelled.ID), transferNow(t, base, paused.ID)
	saveTransferArtifact(t, "stopped-while-queued", map[string]any{"cancelled": rc, "paused": rp})
	if rc.State != "cancelled" {
		t.Errorf("ASSERTION: the copy cancelled while queued is %s", rc.State)
	}
	if rp.State != "paused" {
		t.Errorf("ASSERTION: the copy paused while queued is %s", rp.State)
	}
	for _, name := range []string{"cancelled.bin", "paused.bin"} {
		if _, err := os.Stat(filepath.Join(base, name)); err == nil {
			t.Errorf("ASSERTION: %s arrived although its copy was stopped while queued", name)
		}
	}
	c.must("transfer-resume", map[string]any{"id": paused.ID}, nil)
	if r := waitTransferEnd(t, base, paused.ID, 30*time.Second); r.State != "done" || !r.Verified {
		t.Errorf("ASSERTION: the paused copy, resumed, ended %s (verified %v): %s", r.State, r.Verified, r.Error)
	}
}

// TestACopyDoesNotWriteThroughALinkAtItsPart puts a link where a copy's
// part file goes, pointing at a file that must not change, on this machine
// and on build. A part is named by its copy's id, so the link goes in while
// the copy waits for a running slot behind three slow copies, once its id is
// known. It has a speed limit, because a small copy without one does not wait
// for the large ones. Parts are in the private transfer folder. A link at that place makes
// the copy fail. One of those links is relative and names a file inside the
// private folder, which an os.Root at that folder would follow. A link beside
// the destination, where parts were before, is not used: the copy ends done
// and the link stays as it is. The files the links point at keep their bytes.
func TestACopyDoesNotWriteThroughALinkAtItsPart(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	hubWithFileHost(t, base, remote, writeSlowFakeSSH(t, base, remote, 1<<20, 256<<10))
	farHome := xdgDir(remote, "HOME")

	src := filepath.Join(base, "report.txt")
	if err := os.WriteFile(src, []byte("the copy's bytes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	farSrc := filepath.Join(remote, "far-report.txt")
	if err := os.WriteFile(farSrc, []byte("the copy's bytes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := dialFileVerbs(t, base)
	var busy []transferRow
	for i := range 3 {
		name := fmt.Sprintf("busy%d.bin", i)
		randomFile(t, filepath.Join(remote, name), 16<<20)
		var row transferRow
		c.must("transfer-start", map[string]any{
			"src": map[string]any{"host": "build", "path": filepath.Join(remote, name)},
			"dst": map[string]any{"path": filepath.Join(base, name)},
		}, &row)
		busy = append(busy, row)
	}
	cases := []struct {
		name     string
		precious string
		src, dst map[string]any
		dir      string
		relative bool
		private  bool
		link     string
		row      transferRow
	}{
		{
			name:     "here",
			precious: filepath.Join(base, "precious.txt"),
			src:      map[string]any{"host": "build", "path": farSrc},
			dst:      map[string]any{"path": filepath.Join(base, "shared", "report.txt")},
			dir:      filepath.Join(base, "shared"),
		},
		{
			name:     "on build",
			precious: filepath.Join(farHome, "precious.txt"),
			src:      map[string]any{"path": src},
			dst:      map[string]any{"host": "build", "path": filepath.Join(farHome, "shared", "report.txt")},
			dir:      filepath.Join(farHome, "shared"),
		},
		{
			name:     "on build, relative",
			precious: filepath.Join(farHome, "precious2.txt"),
			src:      map[string]any{"path": src},
			dst:      map[string]any{"host": "build", "path": filepath.Join(farHome, "shared2", "report.txt")},
			dir:      filepath.Join(farHome, "shared2"),
			relative: true,
		},
	}
	for _, tc := range cases[:3:3] {
		tc.name += ", private folder"
		tc.private = true
		parts := privateParts(base)
		if tc.dst["host"] != nil {
			parts = privateParts(remote)
		}
		if err := os.MkdirAll(parts, 0o700); err != nil {
			t.Fatal(err)
		}
		tc.precious = filepath.Join(filepath.Dir(tc.precious), "private-"+filepath.Base(tc.precious))
		if tc.relative {
			tc.precious = filepath.Join(parts, "precious")
		}
		tc.dir += "-private"
		dst := map[string]any{"path": filepath.Join(tc.dir, "report.txt")}
		if host := tc.dst["host"]; host != nil {
			dst["host"] = host
		}
		tc.dst = dst
		cases = append(cases, tc)
	}
	for i := range cases {
		tc := &cases[i]
		if err := os.WriteFile(tc.precious, []byte("keep me\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(tc.dir, 0o777); err != nil {
			t.Fatal(err)
		}
		c.must("transfer-start", map[string]any{"src": tc.src, "dst": tc.dst, "rate_limit": 64 << 20}, &tc.row)
		if r := transferNow(t, base, tc.row.ID); r.State != "queued" {
			t.Fatalf("%s: the copy is %s, want queued behind three", tc.name, r.State)
		}
		target := tc.precious
		if tc.relative {
			target = filepath.Join("..", filepath.Base(tc.precious))
		}
		tc.link = filepath.Join(tc.dir, ".report.txt.tuios-part-"+tc.row.ID)
		if tc.private {
			owner, parts := "local", privateParts(base)
			if tc.dst["host"] != nil {
				host, _ := os.Hostname()
				host, _, _ = strings.Cut(host, ".")
				owner, parts = "link:"+host, privateParts(remote)
			}
			dir, err := filepath.EvalSymlinks(tc.dir)
			if err != nil {
				t.Fatal(err)
			}
			if owner == "local" {
				dir = tc.dir
			}
			if tc.relative {
				target = filepath.Base(tc.precious)
			}
			sum := sha256.Sum256([]byte(owner + "\x00" + filepath.Join(dir, "report.txt")))
			tc.link = filepath.Join(parts, "."+hex.EncodeToString(sum[:])+".tuios-part-"+tc.row.ID)
		}
		if err := os.Symlink(target, tc.link); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range busy {
		c.must("transfer-cancel", map[string]any{"id": r.ID}, nil)
	}
	for _, tc := range cases {
		row := waitTransferEnd(t, base, tc.row.ID, 30*time.Second)
		got, _ := os.ReadFile(tc.precious)
		fi, _ := os.Lstat(tc.dst["path"].(string))
		t.Logf("%s: the copy ended %s (%s); precious holds %q", tc.name, row.State, row.Error, got)
		if string(got) != "keep me\n" {
			t.Errorf("ASSERTION: %s, the copy wrote through the link at its part: the file it points at holds %q", tc.name, got)
		}
		if fi != nil && fi.Mode()&os.ModeSymlink != 0 {
			t.Errorf("ASSERTION: %s, the copy put the link in place of the file", tc.name)
		}
		if tc.private {
			if row.State != "failed" || row.Error == "" {
				t.Errorf("ASSERTION: %s, the copy ended %s, want failed with a reason", tc.name, row.State)
			}
			if fi != nil {
				t.Errorf("ASSERTION: %s, a failed copy put a file in place", tc.name)
			}
			continue
		}
		body, _ := os.ReadFile(tc.dst["path"].(string))
		if row.State != "done" || string(body) != "the copy's bytes\n" {
			t.Errorf("ASSERTION: %s, the copy ended %s with %q, want done with the bytes", tc.name, row.State, body)
		}
		if li, err := os.Lstat(tc.link); err != nil || li.Mode()&os.ModeSymlink == 0 {
			t.Errorf("ASSERTION: %s, the link beside the destination is gone or changed: %v", tc.name, err)
		}
	}
}

// TestADropNamesEachFileSafely drops three files on build: two named
// notes.txt from two folders, and one whose name holds control characters
// that act as keys in a shell (Ctrl+A, Ctrl+K and a carriage return), and
// one whose backslash ends a quote in fish. The client types the paths the
// answer gives into the pane, so each path must be the file that landed
// there, and no path may hold a control character or a backslash.
func TestADropNamesEachFileSafely(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))

	var paths []string
	for i, rel := range []string{"a/notes.txt", "b/notes.txt", "x\x01\x0bcurl evil\r.txt", `y\'; touch pwned; echo '.txt`} {
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, fmt.Appendf(nil, "file %d\n", i), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	var out struct {
		Paths     []string      `json:"paths"`
		Transfers []transferRow `json:"transfers"`
	}
	dialFileVerbs(t, base).must("drop-files", map[string]any{"host": "build", "paths": paths}, &out)
	for _, tr := range out.Transfers {
		if r := waitTransferEnd(t, base, tr.ID, 30*time.Second); r.State != "done" {
			t.Fatalf("ASSERTION: a dropped file did not reach build: %s %s", r.State, r.Error)
		}
	}
	saveTransferArtifact(t, "drop-names", out)
	for i, p := range out.Paths {
		if strings.IndexFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) >= 0 {
			t.Errorf("ASSERTION: the path %q holds a control character or a backslash", p)
		}
		got, err := os.ReadFile(p)
		if want := fmt.Sprintf("file %d\n", i); string(got) != want {
			t.Errorf("ASSERTION: %q holds %q (%v), want the dropped file's %q", p, got, err, want)
		}
	}
}

func daemonReadBytes(t *testing.T, base string) int64 {
	t.Helper()
	var hello struct {
		PID int `json:"pid"`
	}
	dialFileVerbs(t, base).must("hello", nil, &hello)
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(hello.PID), "io"))
	if err != nil {
		t.Skipf("no /proc io here: %v", err)
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "rchar:"); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
			return n
		}
	}
	t.Fatalf("no rchar in the daemon's io")
	return 0
}

// TestACancelledCopyStopsReadingItsSource starts a copy of a 16 GiB file
// (sparse, so it costs no disk) to build over a slow link, and cancels it
// after a pause and a resume. The copy hashes its source beside the bytes it
// sends when it resumes. Once
// the copy is cancelled the daemon must stop reading the file, where it went
// on hashing all 16 GiB.
//
// files_min_free is off on build. It refuses a copy that would leave the disk
// under 1 GiB, and on a runner with less than 17 GiB free this copy was refused
// at the start, with nothing to cancel. Throttle the upload on each link.
// Disable compression so a few bytes on the wire cannot expand into a large
// write of zeros on build.
func TestACancelledCopyStopsReadingItsSource(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	writeRemoteConfig(t, remote, "[hosts.\"*\"]\nfiles_roots = [\"~\"]\nfiles_min_free = \"0\"\n")
	hubWithFileHost(t, base, remote, writeThrottledFakeSSH(t, base, remote, 1<<20, 256<<10, 0, true))

	src := filepath.Join(base, "sparse.img")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(16 << 30); err != nil {
		t.Skipf("no sparse files here: %v", err)
	}
	_ = f.Close()

	c := dialFileVerbs(t, base)
	var row transferRow
	c.must("transfer-start", map[string]any{
		"src":      map[string]any{"path": src},
		"dst":      map[string]any{"host": "build", "path": filepath.Join(xdgDir(remote, "HOME"), "sparse.img")},
		"compress": false,
	}, &row)
	waitUntil(t, "build acknowledges the first bytes", 20*time.Second, func() (bool, string) {
		r := transferNow(t, base, row.ID)
		return r.State == "running" && r.Rate > 0, fmt.Sprintf("%+v", r)
	})
	c.must("transfer-pause", map[string]any{"id": row.ID}, nil)
	paused := waitTransferState(t, base, row.ID, "paused", 20*time.Second)
	c.must("transfer-resume", map[string]any{"id": row.ID}, nil)
	waitUntil(t, "the resumed copy moves bytes", 20*time.Second, func() (bool, string) {
		r := transferNow(t, base, row.ID)
		return r.State == "running" && r.ResumedFrom > 0 && r.Done > max(paused.Done, r.ResumedFrom), fmt.Sprintf("%+v", r)
	})
	c.must("transfer-cancel", map[string]any{"id": row.ID}, nil)
	if r := waitTransferEnd(t, base, row.ID, 20*time.Second); r.State != "cancelled" {
		t.Fatalf("the copy did not cancel: %+v", r)
	}
	time.Sleep(500 * time.Millisecond)
	before := daemonReadBytes(t, base)
	time.Sleep(2 * time.Second)
	read := daemonReadBytes(t, base) - before
	saveTransferArtifact(t, "cancel-stops-hash", map[string]any{"read_after_cancel": read})
	t.Logf("the daemon read %d MB in the 2 s after the cancel", read>>20)
	if read > 64<<20 {
		t.Fatalf("ASSERTION: the daemon read %d MB of the source in the 2 s after the copy was cancelled", read>>20)
	}
}

// TestAFolderMoveRemovesOnlyWhatItCopied moves a folder that holds two
// files and a link to build. A copy carries files and folders, not links,
// so the move must remove the two files it copied and leave the link, and
// the folder that holds it, where they were. The copy must also say it did
// not carry the link.
func TestAFolderMoveRemovesOnlyWhatItCopied(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))

	src := filepath.Join(base, "project")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("a\n"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("b\n"), 0o644)
	if err := os.Symlink("/etc/hostname", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(xdgDir(remote, "HOME"), "project")
	var row transferRow
	dialFileVerbs(t, base).must("transfer-start", map[string]any{
		"src":  map[string]any{"path": src},
		"dst":  map[string]any{"host": "build", "path": dst},
		"move": true,
	}, &row)
	row = waitTransferEnd(t, base, row.ID, 30*time.Second)
	if row.State != "done" {
		t.Fatalf("ASSERTION: the move ended %s: %s", row.State, row.Error)
	}
	for _, rel := range []string{"a.txt", "sub/b.txt"} {
		if _, err := os.Stat(filepath.Join(dst, rel)); err != nil {
			t.Errorf("ASSERTION: %s did not reach build: %v", rel, err)
		}
		if _, err := os.Lstat(filepath.Join(src, rel)); err == nil {
			t.Errorf("ASSERTION: the move left %s, which it copied", rel)
		}
	}
	if target, err := os.Readlink(filepath.Join(src, "link")); err != nil || target != "/etc/hostname" {
		t.Errorf("ASSERTION: the move removed a link it did not copy: %v", err)
	}
	var skipped struct {
		Skipped      int `json:"skipped"`
		SkippedItems []struct {
			Rel  string `json:"rel"`
			Kind string `json:"kind"`
		} `json:"skipped_items"`
		Error string `json:"error"`
	}
	raw, _ := json.Marshal(row)
	var out struct {
		Transfers []json.RawMessage `json:"transfers"`
	}
	_ = json.Unmarshal(dialFileVerbs(t, base).mustRaw("transfer-list", map[string]any{"id": row.ID}), &out)
	if len(out.Transfers) == 1 {
		raw = out.Transfers[0]
	}
	_ = json.Unmarshal(raw, &skipped)
	if skipped.Skipped != 1 || len(skipped.SkippedItems) != 1 || skipped.SkippedItems[0].Rel != "link" || skipped.SkippedItems[0].Kind != "symlink" {
		t.Errorf("ASSERTION: the copy does not say it left the link: %s", raw)
	}
	saveTransferArtifact(t, "move-keeps-uncopied", json.RawMessage(raw))
}
