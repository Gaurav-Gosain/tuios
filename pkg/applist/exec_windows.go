package applist

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func executable(info fs.FileInfo) bool {
	ext := strings.ToLower(filepath.Ext(info.Name()))
	if ext == "" {
		return false
	}
	for _, want := range pathExt() {
		if ext == want {
			return true
		}
	}
	return false
}

func pathExt() []string {
	raw := os.Getenv("PATHEXT")
	if raw == "" {
		raw = ".COM;.EXE;.BAT;.CMD"
	}
	parts := strings.Split(raw, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Argv is the argv that runs e as a pane's own process. CreateProcess only
// starts real executables; a batch file runs through the interpreter cmd
// itself would hand it to.
//
// An entry carrying an Exec is run by it verbatim, the same as on unix. Nothing
// on Windows produces one, since desktop entries are a unix concept, but the
// field is on Entry everywhere and an entry that carries one means it.
func (e Entry) Argv() []string {
	if len(e.Exec) > 0 {
		return append([]string(nil), e.Exec...)
	}
	switch strings.ToLower(filepath.Ext(e.Path)) {
	case ".bat", ".cmd":
		return []string{"cmd.exe", "/c", e.Path}
	}
	return []string{e.Path}
}
