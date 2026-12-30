// Package framecache keeps the last screen of each session on disk, so that a
// client can draw a session before its attach answers.
//
// Each screen is one file under the user cache:
//
//	$XDG_CACHE_HOME/tuios/frames/<host>-<session>
//
// Both parts of the name are hashes, so a session name cannot name a file
// outside the folder, and all the files of one host share a prefix. A file
// holds what the panes showed. The folder has mode 0700 and each file 0600.
package framecache

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/adrg/xdg"
)

// Max is the most screens the folder holds. The oldest go first.
const Max = 32

var (
	mu  sync.Mutex
	off bool
)

// Dir is the folder with the screens, or "" when there is no user cache.
func Dir() string {
	if xdg.CacheHome == "" {
		return ""
	}
	return filepath.Join(xdg.CacheHome, "tuios", "frames")
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:12])
}

func fileName(host, session string) string { return hash(host) + "-" + hash(session) }

// Path is the file with the screen of the session on the host.
func Path(host, session string) string {
	return filepath.Join(Dir(), fileName(host, session))
}

// SetOff turns the saving off or on for this process. Turning it off deletes
// the folder.
func SetOff(v bool) {
	mu.Lock()
	defer mu.Unlock()
	if v && !off {
		removeAll()
	}
	off = v
}

// RemoveAll deletes the folder.
func RemoveAll() {
	mu.Lock()
	defer mu.Unlock()
	removeAll()
}

func removeAll() {
	if dir := Dir(); dir != "" {
		_ = os.RemoveAll(dir)
	}
}

// Save writes the screen of the session on the host. It writes nothing when
// saving is off, or when wanted, asked just before the write, says no.
func Save(dir, host, session string, data []byte, wanted func() bool) {
	mu.Lock()
	defer mu.Unlock()
	if off || dir == "" || !wanted() {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	path := filepath.Join(dir, fileName(host, session))
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		_ = os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return
	}
	prune(dir)
}

// Load reads the screen of the session on the host. It returns nil when there
// is none.
func Load(host, session string) []byte {
	mu.Lock()
	defer mu.Unlock()
	if off || Dir() == "" {
		return nil
	}
	data, err := os.ReadFile(Path(host, session))
	if err != nil {
		return nil
	}
	return data
}

// Remove deletes the screen of the session on the host.
func Remove(host, session string) {
	mu.Lock()
	defer mu.Unlock()
	if Dir() != "" {
		_ = os.Remove(Path(host, session))
	}
}

// RemoveHost deletes the screens of every session on the host.
func RemoveHost(host string) { KeepSessions(Dir(), host, nil) }

// KeepSessions deletes the screens of the host's sessions that sessions does
// not name.
func KeepSessions(dir, host string, sessions []string) {
	keep := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		keep[fileName(host, s)] = true
	}
	prefix := hash(host) + "-"
	sweep(dir, func(name string) bool { return !strings.HasPrefix(name, prefix) || keep[name] })
}

// KeepHosts deletes the screens of every host that hosts does not name.
func KeepHosts(dir string, hosts []string) {
	keep := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		keep[hash(h)] = true
	}
	sweep(dir, func(name string) bool {
		host, _, _ := strings.Cut(name, "-")
		return keep[host]
	})
}

func sweep(dir string, keep func(name string) bool) {
	mu.Lock()
	defer mu.Unlock()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && !keep(e.Name()) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func prune(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= Max {
		return
	}
	type aged struct {
		name string
		at   time.Time
	}
	files := make([]aged, 0, len(entries))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			files = append(files, aged{e.Name(), info.ModTime()})
		}
	}
	sortx.SortFunc(files, func(a, b aged) int { return b.at.Compare(a.at) })
	for _, f := range files[min(Max, len(files)):] {
		_ = os.Remove(filepath.Join(dir, f.name))
	}
}
