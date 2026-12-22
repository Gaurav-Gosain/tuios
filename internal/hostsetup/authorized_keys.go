package hostsetup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

// AuthorizedKeysHas reports whether the file holds pub on any line, whatever
// the options and comment of that line. A missing file holds nothing.
func AuthorizedKeysHas(path string, pub ssh.PublicKey) (bool, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the file the person names
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	want := pub.Marshal()
	for len(data) > 0 {
		k, _, _, rest, err := ssh.ParseAuthorizedKey(data)
		if err != nil {
			i := strings.IndexByte(string(data), '\n')
			if i < 0 {
				break
			}
			data = data[i+1:]
			continue
		}
		if string(k.Marshal()) == string(want) {
			return true, nil
		}
		data = rest
	}
	return false, nil
}

// CheckAuthorizedKeysModes checks the authorized keys file the way sshd's
// StrictModes does, so the pairing does not end with a key that cannot log
// in. sshd refuses the file when it, its folder, or any folder above it up to
// the home folder is writable by others or owned by another user. A file
// outside the home folder is checked with its folder only, as sshd cannot
// be asked which root it walks to.
//
// Writable by anyone, or owned by another user, is refused: anyone could
// have put a key there already. Writable by the group is a warning, because
// Debian's sshd accepts a group that holds only the user.
func CheckAuthorizedKeysModes(path string, stderr io.Writer) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	check := []string{path, filepath.Dir(path)}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		home = filepath.Clean(home)
		if rel, ok := pathroot.Within(home, filepath.Dir(path)); ok && rel != "." {
			for dir := filepath.Dir(filepath.Dir(path)); ; dir = filepath.Dir(dir) {
				check = append(check, dir)
				if dir == home || dir == filepath.Dir(dir) {
					break
				}
			}
		}
	}
	uid := os.Getuid()
	for _, p := range check {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		mode := fi.Mode().Perm()
		if mode&0o002 != 0 {
			return errfmt.Errorf("anyone can write to %s (mode %04o). sshd does not use keys under it. Run chmod o-w %s", p, mode, p)
		}
		if owner, ok := procinfo.FileOwner(fi); ok && owner != 0 && owner != uid {
			return errfmt.Errorf("another user owns %s. sshd does not use keys under it. Make it yours or use another --authorized-keys file", p)
		}
		if mode&0o020 != 0 {
			fmt.Fprintf(stderr, "Warning: the group can write to %s (mode %04o). sshd does not use keys under it unless the group holds only you. Run chmod g-w %s\n", p, mode, p)
		}
	}
	return nil
}

// PinnedKey is a key line whose forced command runs tuios stdio-proxy --as
// Name. Pair is the --pair id that tuios pair added, empty on a line from
// before pair ids.
type PinnedKey struct {
	Name string
	Pair string
	// Fingerprint is the SHA256 fingerprint of the key.
	Fingerprint string
}

var (
	pinnedNamePattern = lazyre.New(`stdio-proxy\s+--as[ =]([A-Za-z0-9._-]+)`)
	pinnedPairPattern = lazyre.New(`\s--pair[ =]([A-Za-z0-9]+)`)
)

// PinnedKeys lists the key lines of the file at path that pin a link to a
// name. A file that cannot be read lists none.
func PinnedKeys(path string) []PinnedKey {
	data, err := os.ReadFile(path) //nolint:gosec // the file the person names
	if err != nil {
		return nil
	}
	var keys []PinnedKey
	for line := range strings.SplitSeq(string(data), "\n") {
		pub, _, opts, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			continue
		}
		for _, opt := range opts {
			if !strings.HasPrefix(strings.ToLower(opt), "command=") {
				continue
			}
			m := pinnedNamePattern().FindStringSubmatch(opt)
			if m == nil {
				continue
			}
			k := PinnedKey{Name: m[1], Fingerprint: gossh.FingerprintSHA256(pub)}
			if p := pinnedPairPattern().FindStringSubmatch(opt); p != nil {
				k.Pair = p[1]
			}
			keys = append(keys, k)
		}
	}
	return keys
}

// UnpairedPin returns the file of a key line that pins name and carries no
// pair id, from the files sshd reads by default, or "". Such a key opens a
// [hosts.NAME] table that any command writes, so a new table of that name
// would let a removed device in again.
func UnpairedPin(name string) string {
	for _, path := range AuthorizedKeysFiles() {
		for _, k := range PinnedKeys(path) {
			if k.Pair == "" && strings.EqualFold(k.Name, name) {
				return path
			}
		}
	}
	return ""
}
