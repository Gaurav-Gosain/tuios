//go:build unix || js

package applist

import (
	"io/fs"
	"os"
	"slices"
	"syscall"
)

func executable(info fs.FileInfo) bool {
	mode := info.Mode().Perm()
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return mode&0o111 != 0
	}

	uid := os.Getuid()
	if uid == 0 {
		return mode&0o111 != 0
	}
	if uint32(uid) == st.Uid {
		return mode&0o100 != 0
	}
	if uint32(os.Getgid()) == st.Gid {
		return mode&0o010 != 0
	}
	if groups, err := os.Getgroups(); err == nil && slices.Contains(groups, int(st.Gid)) {
		return mode&0o010 != 0
	}
	return mode&0o001 != 0
}

// Argv is the argv that runs e as a pane's own process.
//
// An entry carrying an Exec is run by it verbatim. Its Path is the .desktop
// file, which is not a program, and its arguments are part of what the entry
// means: dropping them runs something else. Otherwise the listed path is
// directly executable on unix, so it is the whole command.
func (e Entry) Argv() []string {
	if len(e.Exec) > 0 {
		return append([]string(nil), e.Exec...)
	}
	return []string{e.Path}
}
