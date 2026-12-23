// Package openedcopy keeps the copies tuios makes of files on other machines
// so a program on this desktop can open them: the rail's o on a row of a far
// listing.
//
// Each copy has a place of its own under the user cache:
//
//	$XDG_CACHE_HOME/tuios/opened/<host>/<hash>/<name>
//	$XDG_CACHE_HOME/tuios/opened/<host>/<hash>.json
//
// The hash is of the host and the far path, so the same far file always lands
// in the same place, and opening it again can reuse the copy. The record
// beside it says what the far file and the copy looked like when the copy
// ended. Its modification time is when the copy was last opened, which is what
// Sweep reads.
//
// The far name is whatever the program that made the file chose, so it goes
// through SafeName before it is part of a path here. The hash folder is a
// fixed-width hex word, so nothing the far machine says can name a folder
// outside the cache.
package openedcopy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/adrg/xdg"
)

const recordExt = ".json"

const nameMax = 180

// Root is the folder every copy is under: tuios/opened in the cache home,
// read as the rest of tuios reads its folders (adrg/xdg). os.UserCacheDir
// would ignore XDG_CACHE_HOME on macOS, and put the copies where the person
// did not say tuios keeps its cache.
func Root() (string, error) {
	if xdg.CacheHome == "" {
		return "", errors.New("no cache folder: neither XDG_CACHE_HOME nor HOME is set")
	}
	return filepath.Join(xdg.CacheHome, "tuios", "opened"), nil
}

// Place is where the copy of one far path goes.
type Place struct {
	// Dir is the copy's own folder, and Path the copy in it.
	Dir  string
	Path string
	// Record is the file that describes the copy.
	Record string
}

// PlaceFor is the place of host's path under root. name is the name to give
// the copy, as the listing showed it.
func PlaceFor(root, host, farPath, name string) (Place, error) {
	sum := sha256.Sum256([]byte(host + "\x00" + farPath))
	hash := hex.EncodeToString(sum[:8])
	hostDir := filepath.Join(root, SafeName(host))
	p := Place{
		Dir:    filepath.Join(hostDir, hash),
		Record: filepath.Join(hostDir, hash+recordExt),
	}
	p.Path = filepath.Join(p.Dir, SafeName(name))
	if !Inside(root, p.Path) || filepath.Dir(p.Path) != p.Dir {
		return Place{}, errfmt.Errorf("the copy of %q would land outside %s", name, root)
	}
	return p, nil
}

// Inside reports whether p is root or under it, by the cleaned paths.
func Inside(root, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

var windowsReserved = []string{
	"CON", "PRN", "AUX", "NUL",
	"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
	"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
}

// SafeName makes a far name into one path element here. It puts _ in place
// of a separator of either kind, of every control character and of every
// character a file name cannot hold on some system, and never answers "", "."
// or "..". So ..\..\x is .._.._x, in the copy's own folder. The extension stays, so a
// [[files.open]] rule still matches the copy.
func SafeName(name string) string {
	name = strings.ToValidUTF8(name, "_")
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			b.WriteByte('_')
		case strings.ContainsRune(`/\:<>"|?*`, r):
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.TrimLeft(strings.TrimRight(b.String(), " ."), " ")
	if strings.Trim(name, ".") == "" {
		return "file"
	}
	stem, _, _ := strings.Cut(name, ".")
	if slices.Contains(windowsReserved, strings.ToUpper(stem)) {
		name = "_" + name
	}
	if len(name) > nameMax {
		ext := filepath.Ext(name)
		if len(ext) > 16 {
			ext = ""
		}
		cut := nameMax - len(ext)
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		base := strings.TrimRight(name[:cut], " .")
		if strings.Trim(base, ". ") == "" {
			base = "file"
		}
		name = base + ext
		if stem, _, _ := strings.Cut(name, "."); slices.Contains(windowsReserved, strings.ToUpper(stem)) {
			name = "_" + name
		}
	}
	return name
}

// Record describes a copy as it was when the copy ended.
type Record struct {
	Host string `json:"host"`
	Path string `json:"path"`
	Dir  bool   `json:"dir,omitempty"`
	// Far is the far file's fingerprint when it was copied, and Local the
	// copy's when the copy ended. A copy whose fingerprint is not Local any
	// more was changed here.
	Far   string `json:"far"`
	Local string `json:"local"`
}

// ReadRecord reads a copy's record. A record that is not there is ok false.
func ReadRecord(path string) (Record, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Record{}, false
	}
	var r Record
	if jsonx.Unmarshal(data, &r) != nil {
		return Record{}, false
	}
	return r, true
}

// WriteRecord writes a copy's record, owner only.
func WriteRecord(path string, r Record) error {
	data, err := jsonx.Marshal(r)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600, false)
}

// Touch marks a copy as opened now, so Sweep keeps it.
func Touch(record string) {
	now := time.Now()
	_ = os.Chtimes(record, now, now)
}

// Entry is one entry of a folder, as a fingerprint reads it.
type Entry struct {
	Rel   string
	Size  int64
	MTime int64
	Dir   bool
}

// FileFingerprint is a file's fingerprint: its size and modification time in
// Unix ms.
func FileFingerprint(size, mtime int64) string {
	return fmt.Sprintf("file:%d:%d", size, mtime)
}

// TreeFingerprint is a folder's fingerprint: every entry's path, and a file's
// size and modification time. A folder's own time is left out. A program that
// opens the folder can change it and nothing in it.
func TreeFingerprint(entries []Entry) string {
	lines := make([]string, len(entries))
	for i, e := range entries {
		if e.Dir {
			lines[i] = "d " + e.Rel
		} else {
			lines[i] = fmt.Sprintf("f %s %d %d", e.Rel, e.Size, e.MTime)
		}
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return "tree:" + hex.EncodeToString(sum[:])
}

// LocalFingerprint is the fingerprint of the copy at path. It reads links as
// links and follows none.
func LocalFingerprint(path string, dir bool) (string, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !dir {
		return FileFingerprint(fi.Size(), fi.ModTime().UnixNano()), nil
	}
	var entries []Entry
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == path {
			return nil
		}
		rel, err := filepath.Rel(path, p)
		if err != nil {
			return err
		}
		e := Entry{Rel: filepath.ToSlash(rel), Dir: d.IsDir()}
		if !e.Dir {
			info, err := d.Info()
			if err != nil {
				return err
			}
			e.Size, e.MTime = info.Size(), info.ModTime().UnixNano()
		}
		entries = append(entries, e)
		return nil
	})
	if err != nil {
		return "", err
	}
	return TreeFingerprint(entries), nil
}

// Unchanged checks the entire copy folder, including files an editor
// might have placed beside the copy. Never discard an unverifiable copy.
func unchanged(dir string) bool {
	rec, ok := ReadRecord(dir + recordExt)
	if !ok {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].IsDir() != rec.Dir || entries[0].Type()&os.ModeSymlink != 0 {
		return false
	}
	local, err := LocalFingerprint(filepath.Join(dir, entries[0].Name()), rec.Dir)
	return err == nil && local == rec.Local
}

// Sweep removes unchanged copies older than keep.
func Sweep(root string, keep time.Duration, now time.Time) (int, error) {
	if keep <= 0 {
		return 0, nil
	}
	hosts, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, h := range hosts {
		if !h.IsDir() {
			continue
		}
		hostDir := filepath.Join(root, h.Name())
		items, err := os.ReadDir(hostDir)
		if err != nil {
			continue
		}
		for _, it := range items {
			info, err := it.Info()
			if err != nil {
				continue
			}
			hash, isRecord := strings.CutSuffix(it.Name(), recordExt)
			if !isRecord || len(hash) != 16 {
				continue
			}
			if now.Sub(info.ModTime()) < keep {
				continue
			}
			if dir := filepath.Join(hostDir, hash); unchanged(dir) && Remove(dir) == nil {
				_ = os.Remove(filepath.Join(hostDir, hash+recordExt))
				removed++
			}
		}
		_ = os.Remove(hostDir)
	}
	return removed, nil
}

// Trim removes the copies under root that were opened longest ago until the
// copies hold at most maxBytes. A copy whose folder is keep stays. It answers
// how many copies it removed.
func Trim(root string, maxBytes int64, keep string) (int, error) {
	n, _, err := trimCopies(root, maxBytes, keep)
	return n, err
}

// Clear removes only unchanged copies, including empty files.
func Clear(root string) (int, int64, error) {
	return trimCopies(root, -1, "")
}

func trimCopies(root string, maxBytes int64, keep string) (int, int64, error) {
	hosts, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	type held struct {
		dir  string
		size int64
		at   time.Time
	}
	var all []held
	var total int64
	for _, h := range hosts {
		if !h.IsDir() {
			continue
		}
		hostDir := filepath.Join(root, h.Name())
		items, err := os.ReadDir(hostDir)
		if err != nil {
			continue
		}
		for _, it := range items {
			if !it.IsDir() {
				continue
			}
			c := held{dir: filepath.Join(hostDir, it.Name())}
			if info, err := os.Stat(c.dir + recordExt); err == nil {
				c.at = info.ModTime()
			} else if info, err := it.Info(); err == nil {
				c.at = info.ModTime()
			}
			_ = filepath.WalkDir(c.dir, func(_ string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					if info, err := d.Info(); err == nil {
						c.size += info.Size()
					}
				}
				return nil
			})
			total += c.size
			all = append(all, c)
		}
	}
	sortx.SortFunc(all, func(a, b held) int { return a.at.Compare(b.at) })
	removed := 0
	var bytes int64
	for _, c := range all {
		if total <= maxBytes {
			break
		}
		if c.dir == filepath.Clean(keep) {
			continue
		}
		if !unchanged(c.dir) {
			continue
		}
		if err := Remove(c.dir); err != nil {
			return removed, bytes, err
		}
		bytes += c.size
		_ = os.Remove(c.dir + recordExt)
		total -= c.size
		removed++
		_ = os.Remove(filepath.Dir(c.dir))
	}
	if maxBytes < 0 {
		_ = os.Remove(root)
	}
	return removed, bytes, nil
}

// SetReadOnly takes the write bits off every file under p, or gives the owner
// back the write bit when on is false. p is a file or a folder. Folders keep
// their bits, so Remove and a new copy can still change what they hold.
func SetReadOnly(p string, on bool) error {
	return filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		want := mode &^ 0o222
		if !on {
			want = mode | 0o200
		}
		if want == mode {
			return nil
		}
		return os.Chmod(q, want)
	})
}

// Remove removes p and everything under it. A read-only copy holds files with
// no write bit, which Windows does not let os.RemoveAll remove, so they get
// the write bit back first.
func Remove(p string) error {
	_ = SetReadOnly(p, false)
	return os.RemoveAll(p)
}
