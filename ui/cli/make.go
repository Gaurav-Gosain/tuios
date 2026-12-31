package cli

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"tuios.dev/cell"
	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/ui/cli/editor"
	"tuios.dev/ui/cli/term"
)

// Builder makes a program from a TML file. With one in IO, the editor can
// make a finished app. The program must call RunApp with the file.
type Builder interface {
	// Build returns the program that shows src. system is "windows", "mac"
	// or "linux", or empty for this computer. A Builder that can take a minute
	// the first time also has First(system string) bool, which reports whether
	// the next Build for system is such a build.
	Build(src []byte, system string) ([]byte, error)
	// Ours reports whether Build made the program at path.
	Ours(path string) bool
	// Start runs the program at path in a terminal of o.Cols by o.Rows cells.
	// It calls changed after each change of the screen.
	Start(path string, o editor.Order, changed func()) (editor.Running, error)
}

const checkTime = 10 * time.Second

type maker struct {
	b           Builder
	app         *appFile
	host        *atomic.Pointer[term.Host]
	path        string
	opening     bool
	lastProgram string
}

func (m *maker) wake() {
	if h := m.host.Load(); h != nil {
		h.Wake()
	}
}

func (m *maker) Make(o editor.Order) (editor.Made, error) {
	program, err := m.b.Build(o.Source, "")
	if err != nil {
		return editor.Made{}, err
	}
	path, err := m.place(program)
	if err != nil {
		return editor.Made{}, err
	}
	Built(m.app.path, path, o.Source)
	run, err := m.check(path, o)
	if err != nil {
		return editor.Made{}, err
	}
	m.path, m.lastProgram = path, sum(program)
	return editor.Made{App: run}, nil
}

func (m *maker) First(system string) bool {
	b, ok := m.b.(interface{ First(system string) bool })
	return ok && b.First(system)
}

func (m *maker) check(path string, o editor.Order) (editor.Running, error) {
	run, err := m.b.Start(path, o, m.wake)
	if err != nil {
		return nil, sentence("The app does not start. " + err.Error())
	}
	if err := works(run, o); err != nil {
		run.Close()
		return nil, err
	}
	return run, nil
}

func works(run editor.Running, o editor.Order) error {
	limits := tml.PersonLimits()
	doc, _, err := tml.Check(o.Source, &tml.ValidateOptions{Limits: &limits})
	if err != nil {
		return err
	}
	s, err := loom.New(doc, &loom.Options{Limits: &limits, Placement: "popup"})
	if err != nil {
		return err
	}
	want := wordsOn(s.Render(o.Cols, o.Rows).Cells())
	began := time.Now()
	for time.Since(began) < checkTime {
		time.Sleep(50 * time.Millisecond)
		if run.Ended() {
			return sentence("The app closed right after it started.")
		}
		b := cell.NewBuffer(o.Cols, o.Rows, cell.NewTable())
		run.Draw(b, cell.Rect{W: o.Cols, H: o.Rows})
		have, found := wordsOn(b), 0
		for w := range want {
			if have[w] {
				found++
			}
		}
		if len(want) > 0 && 2*found >= len(want) || strings.Contains(b.String(), questionStart) || len(want) == 0 && time.Since(began) > time.Second {
			return nil
		}
	}
	return sentence("The app started, but it does not show your page.")
}

func wordsOn(b *cell.Buffer) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(b.String(), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) > 1 {
			out[w] = true
		}
	}
	return out
}

func (m *maker) name() string {
	base := filepath.Base(m.app.path)
	if s := strings.TrimSuffix(base, filepath.Ext(base)); s != "" {
		return s
	}
	return "my-app"
}

func numbered(name string, i int) string {
	if i > 1 {
		return name + "-" + strconv.Itoa(i)
	}
	return name
}

func (m *maker) place(program []byte) (string, error) {
	dir, err := filepath.Abs(filepath.Dir(m.app.path))
	if err != nil {
		return "", err
	}
	for i := 1; i < 100; i++ {
		name := numbered(m.name(), i)
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		at := filepath.Join(dir, name)
		if st, err := os.Lstat(at); err == nil {
			if !st.Mode().IsRegular() || !m.b.Ours(at) {
				continue
			}
			old, err := os.ReadFile(at)
			if err != nil || !bytes.Equal(old, program) && (at != m.path || sum(old) != m.lastProgram) {
				continue
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return at, putFile(at, program, 0o755)
	}
	return "", sentence("This folder has too many files with the name of your app.")
}

func putFile(at string, data []byte, mode os.FileMode) error {
	t, err := os.CreateTemp(filepath.Dir(at), ".tml-app-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(t.Name()) }()
	_, err = t.Write(data)
	if err = errors.Join(err, t.Chmod(mode), t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), at)
}

func systemHere() string {
	if runtime.GOOS == "darwin" {
		return "mac"
	}
	return runtime.GOOS
}

func (m *maker) Copy(o editor.Order) (editor.Copied, error) {
	program, err := m.b.Build(o.Source, o.System)
	if err != nil {
		return editor.Copied{}, err
	}
	opened := false
	if o.System == systemHere() {
		if err := m.tryCopy(program, o); err != nil {
			return editor.Copied{}, err
		}
		opened = true
	}
	name := m.name()
	if o.System == "windows" {
		name += ".exe"
	}
	pack, err := packed(name, program, howTo(name, o.System))
	if err != nil {
		return editor.Copied{}, err
	}
	dir := filepath.Dir(m.app.path)
	for i := 1; i < 100; i++ {
		file := numbered(m.name()+"-"+o.System, i) + ".zip"
		at := filepath.Join(dir, file)
		if old, err := os.ReadFile(at); err == nil {
			if bytes.Equal(old, pack) {
				return editor.Copied{Name: file, Opened: opened}, nil
			}
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		return editor.Copied{Name: file, Opened: opened}, putFile(at, pack, 0o644)
	}
	return editor.Copied{}, sentence("This folder has too many copies of your app. Remove some of them.")
}

func (m *maker) tryCopy(program []byte, o editor.Order) error {
	dir, err := os.MkdirTemp(filepath.Dir(m.app.path), ".tml-copy-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	at := filepath.Join(dir, "app")
	if runtime.GOOS == "windows" {
		at += ".exe"
	}
	if err := putFile(at, program, 0o755); err != nil {
		return err
	}
	o.Cols, o.Rows = 80, 24
	run, err := m.check(at, o)
	if err == nil {
		run.Close()
	}
	return err
}

func packed(name string, program []byte, help string) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range []struct {
		name string
		mode os.FileMode
		data []byte
	}{{name, 0o755, program}, {"How to open.txt", 0o644, []byte(help)}} {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
		h.SetMode(f.mode)
		w, err := z.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return b.Bytes(), err
}

func howTo(name, system string) string {
	var s string
	switch system {
	case "windows":
		s = "1. Right-click the ZIP file and choose Extract All.\n" +
			"2. Double-click " + name + ".\n\n" +
			"Windows can say that it does not know this app. If you trust the person who\n" +
			"gave it to you, choose More info, then Run anyway.\n"
	case "mac":
		s = "This app needs a Mac with an Apple chip.\n\n" +
			"1. Double-click the ZIP file.\n" +
			"2. Double-click " + name + ".\n\n" +
			"The Mac can say that it cannot check this app. If you trust the person who gave\n" +
			"it to you, open System Settings, then Privacy & Security, and choose Open Anyway.\n"
	default:
		s = "1. Extract the ZIP file.\n" +
			"2. Open a terminal.\n" +
			"3. Drag the file " + name + " into the terminal.\n" +
			"4. Press Enter.\n"
	}
	return s + "\nTo close the app, press Q.\n"
}

func (m *maker) Open() { m.opening = true }

func (m *maker) run(sio IO) error {
	m.opening = false
	cmd := exec.Command(m.path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, nil, sio.Err
	err := cmd.Run()
	var status *exec.ExitError
	if errors.As(err, &status) && status.ExitCode() == No {
		return nil
	}
	return err
}

func (m *maker) Show() string {
	where := "Your app is " + anywhere(m.path)
	if os.Getenv("SSH_CONNECTION") != "" {
		return where
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-R", m.path)
	case "windows":
		cmd = exec.Command("explorer", "/select,", m.path)
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return where
		}
		cmd = exec.Command("xdg-open", filepath.Dir(m.path))
	}
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
	return where
}

func (m *maker) CopyCommand() string {
	at := anywhere(m.path)
	if tail, ok := strings.CutPrefix(at, "~/"); ok {
		at = "~/" + shellWord(tail)
	} else {
		at = shellWord(at)
	}
	if h := m.host.Load(); h != nil {
		h.Copy(at)
	}
	return "Copied: " + at
}
