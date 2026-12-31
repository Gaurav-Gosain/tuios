package session

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestFileArrivalDuringPublish(t *testing.T) {
	for _, policy := range []string{"keep-both", "skip", "fail"} {
		t.Run(policy, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "report")
			if err := os.WriteFile(partPath(path, "ab"), []byte("second"), 0600); err != nil {
				t.Fatal(err)
			}
			opts := commitOpts{held: func(final string) *verbError {
				if final == path {
					if err := os.WriteFile(path, []byte("first"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			}}
			got, _, skipped, err := commitPart(t.Context(), fileFS{}, path, "ab", "", policy, 0600, 0, opts)
			if policy == "fail" && (err == nil || err.Code != ErrVerbFileExists) || policy != "fail" && err != nil || skipped != (policy == "skip") {
				t.Fatalf("got %s, skipped %v, error %v", got, skipped, err)
			}
			if b, _ := os.ReadFile(path); string(b) != "first" {
				t.Fatalf("original: %q", b)
			}
			if policy == "keep-both" {
				if b, _ := os.ReadFile(got); string(b) != "second" {
					t.Fatalf("second copy: %q", b)
				}
			}
			if _, err := os.Stat(partPath(path, "ab")); !os.IsNotExist(err) {
				t.Fatalf("part remains: %v", err)
			}
		})
	}
}

func TestFileStreamInterruption(t *testing.T) {
	for _, tc := range []struct {
		name         string
		allow, roots []string
		dir          string
	}{
		{"home", []string{"files", "write"}, nil, "dev"},
		{"files", []string{"files"}, nil, "Downloads/tuios"},
		{"selected", []string{"files", "write"}, []string{"~/dev"}, "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, cs, home := defaultCopyDaemon(t)
			d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: tc.allow, FilesRoots: tc.roots, FilesMinFree: "1KiB"}})
			dir := filepath.Join(home, tc.dir)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "result")
			for _, n := range []int{-1, 0, 2, 4} {
				if _, err := d.verbOpenFileStream(cs, mustJSON(map[string]any{"path": path, "mode": "write", "part_id": "ab", "length": 4})); err != nil {
					t.Fatal(err)
				}
				if n < 0 {
					cs.abandon()
				} else {
					near, far := net.Pipe()
					cs.conn = near
					go func() {
						if n > 0 {
							_, _ = far.Write([]byte("data"[:n]))
						}
						_ = far.Close()
					}()
					cs.takeover(bufio.NewReader(near))
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
					t.Fatalf("after %d bytes: %v, %v", n, files, err)
				}
				if _, err := d.verbFileAbort(cs, mustJSON(map[string]any{"path": path, "part_id": "ab"})); err != nil {
					t.Fatal(err)
				}
				if files, err := os.ReadDir(filepath.Join(d.transfers.dir, "parts")); err != nil || len(files) != 0 {
					t.Fatalf("after abort: %v, %v", files, err)
				}
			}
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := copyOneFileAs(d, cs, path, "new", "keep-both"); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(path); string(b) != "original" {
				t.Fatalf("original: %q", b)
			}
			if b, _ := os.ReadFile(path + " 2"); string(b) != "new" {
				t.Fatalf("second copy: %q", b)
			}
			if err := copyOneFile(d, cs, path, "newer"); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(path); string(b) != "newer" {
				t.Fatalf("replaced file: %q", b)
			}
		})
	}
}

func TestFileReservedSpace(t *testing.T) {
	d, cs, home := defaultCopyDaemon(t)
	d.SetLinkPolicies(map[string]config.HostConfig{"v": {Allow: []string{"files", "write"}, FilesMinFree: "1000000TiB"}})
	dir := filepath.Join(home, "dev")
	if err := copyOneFile(d, cs, filepath.Join(dir, "report"), "data"); err == nil || err.Code != ErrVerbDiskFull {
		t.Fatalf("expected disk_full, got %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("files: %v, %v", files, err)
	}
}

func TestFileArrivalNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows trims trailing dots and spaces")
	}
	d, cs, home := defaultCopyDaemon(t)
	dir := filepath.Join(home, "dev")
	names := []string{"report..txt", "draft.", "note ", "Résumé", "Re\u0301sume\u0301", "REPORT..TXT"}
	for _, name := range names {
		path := filepath.Join(dir, name)
		before, statErr := os.ReadFile(path)
		if err := copyOneFileAs(d, cs, path, name, "keep-both"); err != nil {
			t.Fatal(name, err)
		}
		if statErr == nil {
			if b, _ := os.ReadFile(path); string(b) != string(before) {
				t.Fatalf("%q changed to %q", name, b)
			}
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != len(names) {
		t.Fatalf("names: %v, %v", files, err)
	}
}
