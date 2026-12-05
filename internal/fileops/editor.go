package fileops

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/anmitsu/go-shlex"
)

func EditorArgv(setting string) ([]string, error) {
	editor := strings.TrimSpace(setting)
	if editor == "" {
		editor = defaultEditor()
	}
	argv, err := shlex.Split(editor, true)
	if err == nil && len(argv) == 0 {
		err = errors.New("the editor command is empty")
	}
	return argv, err
}

func defaultEditor() string {
	for _, key := range []string{"EDITOR", "VISUAL"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return "vi"
}

func EditorCommand(argv []string, path string, line int) []string {
	cmd := make([]string, 1, len(argv)+2)
	cmd[0] = argv[0]
	n := strconv.Itoa(max(line, 1))
	sub := strings.NewReplacer("{file}", path, "{line}", n)
	named, hasFile := false, false
	for _, a := range argv[1:] {
		if strings.Contains(a, "{file}") || strings.Contains(a, "{line}") {
			named = true
			hasFile = hasFile || strings.Contains(a, "{file}")
		}
	}
	if !named {
		return append(append(cmd, argv[1:]...), editorLineArgs(argv[0], path, line)...)
	}
	for _, a := range argv[1:] {
		cmd = append(cmd, sub.Replace(a))
	}
	if !hasFile {
		cmd = append(cmd, path)
	}
	return cmd
}

func editorLineArgs(editor, path string, line int) []string {
	if line <= 0 {
		return []string{path}
	}
	n := strconv.Itoa(line)
	switch strings.TrimSuffix(filepath.Base(editor), ".exe") {
	case "vi", "vim", "nvim", "view", "nano", "emacs", "emacsclient", "kak":
		return []string{"+" + n, path}
	case "hx", "helix":
		return []string{path + ":" + n}
	}
	return []string{path}
}

func LooksLikeText(sample []byte) bool {
	if bytes.IndexByte(sample, 0) >= 0 {
		return false
	}
	for cut := 0; cut < utf8.UTFMax && cut < len(sample); cut++ {
		if utf8.Valid(sample[:len(sample)-cut]) {
			return true
		}
	}
	return false
}

// CheckEditable says whether an editor can open path. A folder answers isDir.
// A file that is not text, or that tuios could not read, answers a note in
// plain words for the person, with the error under it when there is one.
func CheckEditable(path string) (isDir bool, note string, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, "tuios could not read that file.", err
	}
	if info.IsDir() {
		return true, "", nil
	}
	if !info.Mode().IsRegular() {
		return false, "tuios can edit only text files.", nil
	}
	file, err := os.Open(path)
	if err != nil {
		return false, "tuios could not read that file.", err
	}
	defer file.Close()
	var sample [512]byte
	n, err := file.Read(sample[:])
	if err != nil && !errors.Is(err, io.EOF) {
		return false, "tuios could not read that file.", err
	}
	if n > 0 && !LooksLikeText(sample[:n]) {
		return false, "tuios can not edit that file. It is not a text file.", nil
	}
	return false, "", nil
}
