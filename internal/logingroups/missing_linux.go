package logingroups

import (
	"os"
	"os/user"
	"sync"
	"time"
)

var cache struct {
	sync.Mutex
	key     [2]fileKey
	ok      bool
	missing []string
}

type fileKey struct {
	ino   uint64
	size  int64
	mtime time.Time
}

func statKey(path string) fileKey {
	st, err := os.Stat(path)
	if err != nil {
		return fileKey{}
	}
	k := fileKey{size: st.Size(), mtime: st.ModTime()}
	if sys, ok := st.Sys().(interface{ Ino() uint64 }); ok {
		k.ino = sys.Ino()
	}
	return k
}

// Missing returns the names of the groups the user is in now that this
// process lacks. It reads the group database again only when /etc/group or
// /etc/passwd changed, so a call costs two stats.
func Missing() []string {
	key := [2]fileKey{statKey("/etc/group"), statKey("/etc/passwd")}
	cache.Lock()
	defer cache.Unlock()
	if cache.ok && cache.key == key {
		return cache.missing
	}
	cache.key, cache.ok, cache.missing = key, true, nil
	u, err := user.Current()
	if err != nil {
		return nil
	}
	want, err := u.GroupIds()
	if err != nil {
		return nil
	}
	have, err := os.Getgroups()
	if err != nil {
		return nil
	}
	have = append(have, os.Getgid(), os.Getegid())
	if ids := Diff(have, want); len(ids) > 0 {
		cache.missing = Names(ids)
	}
	return cache.missing
}

// MissingFrom returns the names of the groups this process has that the
// process pid lacks. It reads /proc/pid/status. It returns nil when it cannot
// read it.
func MissingFrom(pid int) []string {
	data, err := os.ReadFile("/proc/" + itoa(pid) + "/status")
	if err != nil {
		return nil
	}
	theirs, ok := statusGroups(data)
	if !ok {
		return nil
	}
	mine, err := os.Getgroups()
	if err != nil {
		return nil
	}
	var want []string
	for _, id := range mine {
		want = append(want, itoa(id))
	}
	if ids := Diff(theirs, want); len(ids) > 0 {
		return Names(ids)
	}
	return nil
}
