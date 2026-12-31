package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"tuios.dev/tml/rows"
	"tuios.dev/ui"
	"tuios.dev/ui/cli/editor"
	"tuios.dev/ui/cli/term"
)

type sentence string

func (s sentence) Error() string { return string(s) }

func runEdit(args []string, sio IO) int {
	fs := newFlags("edit", "edit [FLAGS] [FILE]",
		"Build an app with Toffee, by dragging parts onto a page. The app is a TML file, and each\n"+
			"change is saved. With no FILE, or a FILE that does not exist, the editor asks\n"+
			"what you want to make.\n\n"+
			"The editor never runs the commands of a file.\n\n"+
			"Press ctrl+c to leave.", sio)
	theme := fs.String("theme", "", "the colors: night, day or own (default: night or day, from your terminal)")
	helper := fs.String("helper", "", "who changes the page when you ask in words: "+strings.Join(helperNames(), ", ")+" (default: the first one on this computer)")
	files, code, ok := fs.parseFiles(args)
	if !ok {
		return code
	}
	path := ""
	if len(files) > 0 {
		path = files[0]
	}
	switch *theme {
	case "", editor.ThemeNight, editor.ThemeDay, editor.ThemeOwn:
	default:
		fmt.Fprintf(sio.Err, "%s edit: --theme must be night, day or own.\n", sio.prog)
		return Usage
	}
	if len(files) > 1 || path == "-" {
		fmt.Fprintf(sio.Err, "%s edit: give one TML file. Run %s edit --help for the flags.\n", sio.prog, sio.prog)
		return Usage
	}
	if *helper != "" && !slices.Contains(helperNames(), *helper) {
		fmt.Fprintf(sio.Err, "%s edit: --helper must be one of these: %s.\n", sio.prog, strings.Join(helperNames(), ", "))
		return Usage
	}
	who, err := findHelper(*helper)
	if err != nil {
		fmt.Fprintf(sio.Err, "%s edit: %v. Install it, or use --helper none.\n", sio.prog, err)
		return Usage
	}
	save := &appFile{path: path}
	src, err := save.open()
	if err != nil {
		fmt.Fprintf(sio.Err, "%s edit: %v\n", sio.prog, err)
		return Usage
	}
	var host atomic.Pointer[term.Host]
	opt := editor.Options{Source: src, Save: save.save, List: save.list, Read: save.may.read, Picture: readPicture, There: save.may.there, Theme: *theme, Helper: who,
		Command: func() string { return startWith(sio.prog, "run", save.path) },
		Wake: func() {
			if h := host.Load(); h != nil {
				h.Wake()
			}
		}}
	var made *maker
	if sio.Builder != nil {
		made = &maker{b: sio.Builder, app: save, host: &host}
		opt.Make = made
	}
	e, err := editor.New(opt)
	if err != nil {
		fmt.Fprintf(sio.Err, "%s edit: %s: %v\n", sio.prog, save.path, err)
		return Usage
	}
	for {
		h, code, ok := fs.open(0)
		if !ok {
			return code
		}
		host.Store(h)
		err = h.Run(e.Draw, func(ev ui.Event) bool {
			e.Update(ev)
			return e.Done() || made != nil && made.opening
		})
		if errors.Is(err, term.ErrStopped) {
			e.Leave()
			e.Rescue()
			h.Close()
			break
		}
		h.Close()
		if err != nil {
			fmt.Fprintf(sio.Err, "%s edit: %v\n", sio.prog, err)
			return No
		}
		if made == nil || !made.opening || e.Done() {
			break
		}
		if err := made.run(sio); err != nil {
			e.Tell("Your app closed with an error: "+err.Error(), true)
		}
	}
	return editResult(sio, save, e.Saved(), e.Trouble())
}

func editResult(sio IO, save *appFile, saved bool, trouble string) int {
	if !saved {
		fmt.Fprintf(sio.Err, "Your last change is not saved. %s\n", trouble)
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
	may  *mayRead
}

type mayRead struct {
	sync.Mutex
	mine   bool
	picked []string
}

func (m *mayRead) own(yes bool) {
	m.Lock()
	m.mine = yes
	m.Unlock()
}

func (m *mayRead) read(name string) ([]byte, error) {
	m.Lock()
	m.picked = append(m.picked, name)
	m.Unlock()
	return readRows(name)
}

func (m *mayRead) there(name string) error {
	m.Lock()
	ok := m.mine || slices.Contains(m.picked, name)
	m.Unlock()
	if !ok {
		return editor.ErrNotAllowed
	}
	return there(name)
}

func (a *appFile) open() ([]byte, error) {
	a.may = &mayRead{mine: true}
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
	a.may.own(isMine(a.path, b))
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
	return locked(to, func() error { return a.replace(to, src) })
}

func (a *appFile) replace(to string, src []byte) error {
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
		a.wrote(src)
	}
	return err
}

func (a *appFile) wrote(src []byte) {
	a.last = bytes.Clone(src)
	if a.may != nil && a.may.mine {
		setMine(a.path, src)
	}
}

func (a *appFile) create(title string, src []byte) error {
	names := []string{a.path}
	if a.path == "" {
		base := title
		if filepath.Base(title) == title {
			base = fileName(title)
		}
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
		f, err = os.OpenFile(n, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // #nosec G302 -- the document of the person, as any program saves one.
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
		a.path = n
		a.wrote(src)
		return nil
	}
	return err
}

func (a *appFile) list(dir string) (editor.Folder, error) {
	if dir == "" {
		dir = filepath.Dir(a.path)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return editor.Folder{}, err
	}
	all, err := os.ReadDir(dir)
	if err != nil {
		return editor.Folder{}, sentence("This folder does not open. Choose another folder.")
	}
	f := editor.Folder{Name: filepath.Base(dir), Up: filepath.Dir(dir)}
	if f.Up == dir {
		f.Up = ""
	}
	for _, d := range all {
		at := filepath.Join(dir, d.Name())
		st, err := os.Stat(at)
		if err != nil || !st.IsDir() && !st.Mode().IsRegular() {
			continue
		}
		f.Files = append(f.Files, editor.File{Name: d.Name(), Path: at, Dir: st.IsDir(), Time: st.ModTime()})
	}
	if home, err := os.UserHomeDir(); err == nil {
		if dir == home {
			f.Name = "Home"
		}
		for _, name := range []string{"Downloads", "Documents", "Desktop"} {
			at := filepath.Join(home, name)
			if st, err := os.Stat(at); err == nil && st.IsDir() {
				f.Places = append(f.Places, editor.File{Name: name, Path: at, Dir: true})
			}
		}
	}
	return f, nil
}

func there(name string) error {
	if strings.HasPrefix(name, `\\`) || strings.HasPrefix(name, "//") {
		return nil
	}
	f, err := openRows(name)
	if err == nil {
		_ = f.Close()
	}
	return err
}

func openRows(name string) (*os.File, error) {
	if st, err := os.Stat(name); err == nil && !st.Mode().IsRegular() {
		return nil, errors.New(filepath.Base(name) + " is not a file")
	}
	f, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New(filepath.Base(name) + " is not there")
	}
	if err != nil {
		return nil, errors.New(filepath.Base(name) + " does not open. Check that you may read it")
	}
	return f, nil
}

func readRows(name string) ([]byte, error) {
	f, err := openRows(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, rows.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > rows.MaxBytes {
		return nil, fmt.Errorf("the file is larger than %d bytes. Use a smaller file", rows.MaxBytes)
	}
	return data, nil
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
