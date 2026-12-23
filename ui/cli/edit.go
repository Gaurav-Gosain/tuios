package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"tuios.dev/ui"
	"tuios.dev/ui/cli/editor"
)

var errChangedOutside = errors.New("Another program changed the file. Your last change is not saved. Leave and open it again.")

func runEdit(args []string, sio IO) int {
	fs := newFlags("edit", "edit [FLAGS] [FILE]",
		"Build an app by dragging parts onto a page. The app is a TML file, and each\n"+
			"change is saved. With no FILE, or a FILE that does not exist, the editor asks\n"+
			"what you want to make.\n\n"+
			"The editor never runs the commands of a file.\n\n"+
			"Press ctrl+c to leave.", sio)
	theme := fs.String("theme", "", "the colours: night, day or own (default: night or day, from your terminal)")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	switch *theme {
	case "", editor.ThemeNight, editor.ThemeDay, editor.ThemeOwn:
	default:
		fmt.Fprintf(sio.Err, "%s edit: --theme must be night, day or own.\n", sio.prog)
		return Usage
	}
	if fs.NArg() > 1 || fs.Arg(0) == "-" {
		fmt.Fprintf(sio.Err, "%s edit: give one TML file. Run %s edit --help for the flags.\n", sio.prog, sio.prog)
		return Usage
	}
	save := &appFile{path: fs.Arg(0)}
	src, err := save.open()
	if err != nil {
		fmt.Fprintf(sio.Err, "%s edit: %v\n", sio.prog, err)
		return Usage
	}
	var wake func()
	e, err := editor.New(editor.Options{Source: src, Save: save.write, Theme: *theme, Command: func() string { return startWith(sio.prog, "run", save.path) }, Wake: func() {
		if wake != nil {
			wake()
		}
	}})
	if err != nil {
		fmt.Fprintf(sio.Err, "%s edit: %s: %v\n", sio.prog, save.path, err)
		return Usage
	}
	host, code, ok := fs.open(0)
	if !ok {
		return code
	}
	wake = host.Wake
	err = host.Run(e.Draw, func(ev ui.Event) bool {
		e.Update(ev)
		return e.Done()
	})
	host.Close()
	if err != nil {
		fmt.Fprintf(sio.Err, "%s edit: %v\n", sio.prog, err)
		return No
	}
	if save.last != nil {
		fmt.Fprintf(sio.Err, "Your app is saved in %s\n\nTo start it, type:\n  %s\n\nTo change it, type:\n  %s\n",
			anywhere(save.path), startWith(sio.prog, "run", save.path), startWith(sio.prog, "edit", save.path))
	}
	return OK
}

func startWith(prog, verb, file string) string {
	if file == "" {
		return ""
	}
	name, rest, _ := strings.Cut(prog, " ")
	if _, err := exec.LookPath(name); err != nil {
		if at, err := os.Executable(); err == nil && !strings.Contains(at, "go-build") {
			name = shellWord(at)
		} else {
			name = "go run tuios.dev/ui/cli/cmd/kit@main"
		}
	}
	if rest != "" {
		name += " " + rest
	}
	at := anywhere(file)
	if tail, ok := strings.CutPrefix(at, "~/"); ok {
		return name + " " + verb + " ~/" + shellWord(tail)
	}
	return name + " " + verb + " " + shellWord(at)
}

func anywhere(file string) string {
	at, err := filepath.Abs(file)
	if err != nil {
		return file
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.Separator == '/' {
		if tail, ok := strings.CutPrefix(at, strings.TrimSuffix(home, "/")+"/"); ok {
			return "~/" + tail
		}
	}
	return at
}

func shellWord(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("./_-", r)
	}) {
		return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
	}
	return s
}

type appFile struct {
	path string
	last []byte
}

func (a *appFile) open() ([]byte, error) {
	if a.path == "" {
		return nil, nil
	}
	b, err := readTML(a.path, nil)
	if errors.Is(err, fs.ErrNotExist) {
		if _, lerr := os.Lstat(a.path); lerr == nil {
			return nil, err
		}
		if _, derr := os.Stat(filepath.Dir(a.path)); derr != nil {
			return nil, derr
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.last = b
	return b, nil
}

func (a *appFile) write(title string, src []byte) error {
	if a.last == nil {
		return a.create(title, src)
	}
	to, err := filepath.EvalSymlinks(a.path)
	if err != nil {
		return err
	}
	now, err := os.ReadFile(to)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, a.last) {
		return errChangedOutside
	}
	if bytes.Equal(now, src) {
		return nil
	}
	st, err := os.Stat(to)
	if err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(to), ".tml-edit-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(t.Name()) }()
	_, err = t.Write(src)
	err = errors.Join(err, t.Chmod(st.Mode().Perm()), t.Close())
	if err == nil {
		err = os.Rename(t.Name(), to)
	}
	if err == nil {
		a.last = bytes.Clone(src)
	}
	return err
}

func (a *appFile) create(title string, src []byte) error {
	names := []string{a.path}
	if a.path == "" {
		base := fileName(title)
		names = names[:0]
		for i := 1; i < 100; i++ {
			n := base
			if i > 1 {
				n += "-" + strconv.Itoa(i)
			}
			names = append(names, n+".tml")
		}
	}
	var err error
	for _, n := range names {
		var f *os.File
		f, err = os.OpenFile(n, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = f.Write(src)
		if err = errors.Join(err, f.Close()); err != nil {
			_ = os.Remove(n)
			return err
		}
		a.path, a.last = n, bytes.Clone(src)
		return nil
	}
	return err
}

func fileName(title string) string {
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	name := strings.Join(words, "-")
	if r := []rune(name); len(r) > 40 {
		name = strings.TrimRight(string(r[:40]), "-")
	}
	if name == "" {
		return "my-app"
	}
	return name
}
