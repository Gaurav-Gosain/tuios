package tuie2e

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

const runTempPrefix = "tuios-e2e-run-"

const runTempMark = ".tuios-e2e-run"

var (
	runTempRoot string
	runTempHold *os.File
	runBinBase  string
	runBinRoot  string
	runBinMu    sync.Mutex

	runScratchMu    sync.Mutex
	runScratchPaths = map[string]bool{}
)

const runTempNext = 1 << 22

func startRunTemp() error {
	given := os.Getenv("TMPDIR")
	sweepStaleRunTemps()
	root := ""
	for n := os.Getpid(); root == ""; n += runTempNext {
		dir := filepath.Join("/tmp", runTempPrefix+strconv.Itoa(n))
		if _, err := os.Lstat(dir); err == nil {
			held, free := lockRunTemp(dir)
			if !free {
				continue
			}
			err := os.RemoveAll(dir)
			_ = held.Close()
			if err != nil {
				return err
			}
		}
		if err := os.Mkdir(dir, 0o700); errors.Is(err, fs.ErrExist) {
			continue
		} else if err != nil {
			return err
		}
		root = dir
	}
	hold, err := holdRunTemp(root)
	if err != nil {
		return err
	}
	runTempHold, runTempRoot = hold, root
	if err := os.Setenv("TMPDIR", root); err != nil {
		return err
	}
	probe, err := os.MkdirTemp("", "probe")
	if err != nil {
		return err
	}
	defer os.RemoveAll(probe)
	if filepath.Dir(probe) != root {
		return fmt.Errorf("os.MkdirTemp made %s, not under %s: TMPDIR is not honoured", probe, root)
	}
	startRunBin(given)
	return nil
}

func startRunBin(given string) {
	runBinBase = ""
	if runtime.GOOS != "linux" || given == "" || filepath.Clean(given) == "/tmp" {
		return
	}
	if real, err := filepath.EvalSymlinks(given); err == nil {
		runBinBase = real
	}
}

func inRunBin(path string) bool {
	runBinMu.Lock()
	defer runBinMu.Unlock()
	return runBinRoot != "" && strings.HasPrefix(path, runBinRoot+string(filepath.Separator))
}

func runBinDir(prefix string) (string, error) {
	runBinMu.Lock()
	defer runBinMu.Unlock()
	if runBinRoot == "" && runBinBase != "" {
		dir, err := os.MkdirTemp(runBinBase, runTempPrefix+"bin-")
		if err != nil {
			runBinBase = ""
		}
		runBinRoot = dir
	}
	if runBinRoot == "" {
		return runScratchDir(prefix)
	}
	return os.MkdirTemp(runBinRoot, prefix)
}

func runScratchDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}
	runScratchMu.Lock()
	runScratchPaths[dir] = true
	runScratchMu.Unlock()
	return dir, nil
}

func finishRunTemp(code int) int {
	if runBinRoot != "" {
		if err := os.RemoveAll(runBinRoot); err != nil {
			fmt.Fprintf(os.Stderr, "\ne2e: %s could not be removed: %v\n", runBinRoot, err)
			code = max(code, 1)
		}
	}
	if runTempRoot == "" {
		return code
	}
	left := leftInRunTemp(runTempRoot)
	rmErr := os.RemoveAll(runTempRoot)
	if _, err := os.Lstat(runTempRoot); err == nil || rmErr != nil {
		left = append(left, fmt.Sprintf("  %s itself could not be removed (%v); something still holds or writes into it", runTempRoot, rmErr))
		left = append(left, leftInRunTemp(runTempRoot)...)
	}
	if len(left) == 0 {
		return code
	}
	fmt.Fprintf(os.Stderr, "\ne2e: the tests left %d entries in %s. A test or a shell command it runs that makes one (os.MkdirTemp, mktemp) removes it, or uses t.TempDir:\n%s\n", len(left), runTempRoot, strings.Join(left, "\n"))
	if code == 0 {
		return 1
	}
	return code
}

func leftInRunTemp(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	runScratchMu.Lock()
	defer runScratchMu.Unlock()
	type item struct {
		line string
		size int64
	}
	var items []item
	for _, e := range entries {
		path := filepath.Join(root, e.Name())
		if runScratchPaths[path] || e.Name() == runTempMark || e.Name() == ".DS_Store" {
			continue
		}
		size := folderBytes(path)
		items = append(items, item{fmt.Sprintf("  %s (%s)%s", e.Name(), byteWords(size), leakedPreview(path, e)), size})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].size > items[j].size })
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.line
	}
	return out
}

func leakedPreview(path string, e fs.DirEntry) string {
	const maxBytes, maxLines, maxWidth = 4096, 3, 120
	if e.IsDir() {
		names, _ := os.ReadDir(path)
		var list []string
		for i, n := range names {
			if i == 5 {
				list = append(list, "...")
				break
			}
			list = append(list, n.Name())
		}
		if len(list) == 0 {
			return ": empty folder"
		}
		return ": holds " + strings.Join(list, ", ")
	}
	info, err := e.Info()
	if err != nil || info.Size() == 0 || info.Size() > maxBytes {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var out strings.Builder
	for i, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if i == maxLines {
			break
		}
		if len(line) > maxWidth {
			line = line[:maxWidth] + "..."
		}
		fmt.Fprintf(&out, "\n      | %s", strings.ToValidUTF8(line, "?"))
	}
	return out.String()
}

func folderBytes(path string) int64 {
	var n int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

func byteWords(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func sweepStaleRunTemps() {
	entries, err := os.ReadDir("/tmp")
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), runTempPrefix) {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimPrefix(e.Name(), runTempPrefix))
		if err != nil || pid == os.Getpid() {
			continue
		}
		path := filepath.Join("/tmp", e.Name())
		if _, err := os.Stat(filepath.Join(path, runTempMark)); err != nil {
			continue
		}
		if processAlive(pid) || !ownedByMe(path) {
			continue
		}
		if held, free := lockRunTemp(path); free {
			_ = os.RemoveAll(path)
			_ = held.Close()
		}
	}
}

func holdRunTemp(root string) (*os.File, error) {
	mark := filepath.Join(root, runTempMark)
	f, err := os.OpenFile(mark+".new", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, os.Rename(mark+".new", mark)
}

func lockRunTemp(root string) (held *os.File, free bool) {
	f, err := os.Open(filepath.Join(root, runTempMark))
	if err != nil {
		return nil, false
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, false
	}
	return f, true
}
