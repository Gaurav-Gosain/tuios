package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
)

const (
	mostProgramBytes = 32 << 20
	mostProgramWords = 200
)

func wholePath(name string) string {
	if at, err := filepath.Abs(name); err == nil {
		return at
	}
	return name
}

func realFile(name string) string {
	at := wholePath(name)
	to, err := filepath.EvalSymlinks(at)
	switch {
	case err != nil:
		return at
	case runtime.GOOS == "windows" && strings.EqualFold(to, at), runtime.GOOS == "darwin" && to == "/private"+at:
		return at
	}
	return to
}

func fileWanted(name string) wanted {
	at := wholePath(name)
	return wanted{key: "read " + at, text: fileText(at), now: func() (string, string) {
		to := realFile(name)
		if to == at {
			return "", ""
		}
		return to, fileText(to)
	}}
}

func programWanted(argv []string) wanted {
	text := plainly(commandText(argv))
	return wanted{key: commandKey(argv), text: text, now: func() (string, string) { return programSum(argv), text }}
}

func (d *dataSource) wanted() wanted {
	if d.file != "" {
		return fileWanted(d.file)
	}
	return programWanted(shellLine(d.cmd))
}

func programSum(argv []string) string {
	h, found := sha256.New(), false
	for _, name := range programFiles(argv) {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		st, err := f.Stat()
		if err == nil && st.Mode().IsRegular() && isProgram(f, st) {
			found = true
			fmt.Fprintf(h, "%s\x00%d\x00", name, st.Size())
			if st.Size() > mostProgramBytes {
				fmt.Fprint(h, st.ModTime().UnixNano())
			}
			_, _ = io.Copy(h, io.LimitReader(f, mostProgramBytes))
		}
		_ = f.Close()
	}
	if !found {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func isProgram(f *os.File, st os.FileInfo) bool {
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o111 != 0 {
		return true
	}
	switch strings.ToLower(filepath.Ext(f.Name())) {
	case ".sh", ".bash", ".zsh", ".fish", ".py", ".js", ".mjs", ".ts", ".rb", ".pl", ".php", ".lua", ".awk", ".sed", ".jq", ".ps1", ".bat", ".cmd", ".exe":
		return true
	}
	b := make([]byte, 2)
	n, _ := f.ReadAt(b, 0)
	return string(b[:n]) == "#!"
}

func programFiles(argv []string) []string {
	home, _ := os.UserHomeDir()
	var words []string
	for _, arg := range argv {
		arg = os.ExpandEnv(arg)
		words = append(words, arg)
		words = append(words, strings.FieldsFunc(arg, func(r rune) bool { return strings.ContainsRune("\"'`", r) })...)
		words = append(words, strings.FieldsFunc(arg, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("\"'`;|&()<>=\\", r) })...)
	}
	words = words[:min(len(words), mostProgramWords)]
	dirs, out := []string{""}, []string{}
	for i, w := range words {
		if rest, ok := strings.CutPrefix(w, "~/"); ok {
			words[i] = filepath.Join(home, rest)
		}
		if st, err := os.Stat(words[i]); err == nil && st.IsDir() {
			dirs = append(dirs, words[i])
		}
	}
	for _, dir := range dirs[:min(len(dirs), 8)] {
		for _, w := range words {
			at := w
			if dir != "" && !filepath.IsAbs(w) {
				at = filepath.Join(dir, w)
			}
			if st, err := os.Stat(at); err == nil && st.Mode().IsRegular() && !slices.Contains(out, at) {
				out = append(out, at)
			}
		}
	}
	return out
}
