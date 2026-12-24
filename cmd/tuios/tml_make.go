package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/xpty"
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/cli/editor"
	"tuios.dev/ui/token"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"github.com/Gaurav-Gosain/tuios/internal/release"
	"github.com/Gaurav-Gosain/tuios/internal/tmlpack"
)

type appBuilder struct {
	mu      sync.Mutex
	runners map[string][]byte
	fetch   func(ctx context.Context, goos, arch string) ([]byte, error)
	test    bool
	compile func(ctx context.Context, goos, arch string) ([]byte, error)
	cache   string
	beside  string
}

func newAppBuilder() *appBuilder {
	b := &appBuilder{runners: map[string][]byte{}, fetch: downloadRunner}
	if _, ok := release.ParseVersion(version); ok {
		if dir, err := os.UserCacheDir(); err == nil {
			b.cache = filepath.Join(dir, "tuios", "tml-runner", strings.TrimPrefix(version, "v"))
		}
	} else {
		b.test = true
		if s := thisSource(); s.dir != "" || s.ref != "" {
			b.compile, b.cache = s.build, s.cache()
		}
	}
	if at, err := os.Executable(); err == nil {
		b.beside = filepath.Join(filepath.Dir(at), release.ExecutableName("tml-runner"))
	}
	return b
}

func platformOf(system string) (goos, arch string) {
	goos, arch = runtime.GOOS, runtime.GOARCH
	switch system {
	case "windows", "linux":
		goos, arch = system, "amd64"
	case "mac":
		goos, arch = "darwin", "arm64"
	}
	if goos == runtime.GOOS {
		arch = runtime.GOARCH
	}
	return goos, arch
}

func (b *appBuilder) Build(src []byte, system string) ([]byte, error) {
	goos, arch := platformOf(system)
	run, err := b.runner(goos, arch)
	if err != nil {
		return nil, err
	}
	return tmlpack.Build(bytes.Clone(run), src, goos, arch)
}

func (b *appBuilder) places(goos, arch string) []string {
	var places []string
	if b.beside != "" && goos == runtime.GOOS && arch == runtime.GOARCH {
		places = append(places, b.beside)
	}
	if b.cache != "" {
		places = append(places, filepath.Join(b.cache, goos+"-"+arch))
	}
	return places
}

func (b *appBuilder) First(system string) bool {
	if b.compile == nil {
		return false
	}
	if !b.mu.TryLock() {
		return true
	}
	defer b.mu.Unlock()
	goos, arch := platformOf(system)
	if b.runners[goos+"-"+arch] != nil {
		return false
	}
	for _, at := range b.places(goos, arch) {
		if _, err := os.Stat(at); err == nil {
			return false
		}
	}
	_, err := exec.LookPath("go")
	return err == nil
}

func (b *appBuilder) runner(goos, arch string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := goos + "-" + arch
	if run := b.runners[key]; run != nil {
		return run, nil
	}
	fits := func(run []byte) bool { return bytes.Contains(run, []byte(tmlpack.Marker+goos+"/"+arch+".")) }
	for _, at := range b.places(goos, arch) {
		if run, err := os.ReadFile(at); err == nil && fits(run) {
			b.runners[key] = run
			return run, nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	get := b.fetch
	if b.test {
		get = b.compile
	}
	var run []byte
	err := errors.ErrUnsupported
	if get != nil {
		run, err = get(ctx, goos, arch)
	}
	if b.test && (err != nil || !fits(run)) {
		return nil, errfmt.Errorf("this is a test version of tuios. Install a release to make apps")
	}
	if err != nil {
		if strings.Contains(err.Error(), "has no tml-runner") {
			return nil, errfmt.Errorf("this version of tuios cannot make this app. Update tuios, then try again")
		}
		return nil, errfmt.Errorf("the app needs one file from the internet, and it did not come. Check your connection, then try again")
	}
	if !fits(run) {
		return nil, errfmt.Errorf("the file from the internet is wrong. Update tuios, then try again")
	}
	b.runners[key] = run
	if b.cache != "" && os.MkdirAll(b.cache, 0o700) == nil {
		_ = atomicfile.Write(filepath.Join(b.cache, key), run, 0o600, false)
		if b.test {
			keepOnly(b.cache)
		}
	}
	return run, nil
}

func (b *appBuilder) Ours(path string) bool {
	_, err := tmlpack.ReadFile(path)
	return err == nil
}

type appView struct {
	pty     xpty.Pty
	cmd     *exec.Cmd
	changed func()

	mu     sync.Mutex
	term   *vt.Emulator
	rows   vt.RowMap
	ended  bool
	tab    *cell.Table
	gen    uint32
	styles map[uint16]uint16
	ground cell.Color
	ink    cell.Color
}

func (b *appBuilder) Start(path string, o editor.Order, changed func()) (editor.Running, error) {
	v := &appView{changed: changed, term: vt.NewEmulator(o.Cols, o.Rows)}
	rgb := func(c token.RGB) cell.Color { return cell.RGB(c.R, c.G, c.B) }
	v.ground, v.ink = rgb(o.Ground), rgb(o.Ink)
	v.term.SetDefaultBackgroundColor(o.Ground)
	v.term.SetDefaultForegroundColor(o.Ink)
	pty, cmd, err := ptyspawn.Spawn(o.Cols, o.Rows, func() *exec.Cmd {
		cmd := exec.Command(path)
		cmd.Dir = filepath.Dir(path)
		cmd.Env = append(os.Environ(), "TERM=xterm-256color")
		return cmd
	}, nil)
	if err != nil {
		return nil, err
	}
	v.pty, v.cmd = pty, cmd
	go v.read()
	go func() {
		_ = xpty.WaitProcess(context.Background(), cmd)
		v.mu.Lock()
		v.ended = true
		v.mu.Unlock()
		changed()
	}()
	return v, nil
}

func (v *appView) read() {
	buf := make([]byte, 32<<10)
	for {
		n, err := v.pty.Read(buf)
		if n > 0 {
			v.mu.Lock()
			_, _ = v.term.Write(buf[:n])
			back := v.term.TakeResponses()
			v.mu.Unlock()
			if len(back) > 0 {
				_, _ = v.pty.Write(back)
			}
			v.changed()
		}
		if err != nil {
			return
		}
	}
}

func (v *appView) Draw(b *cell.Buffer, at cell.Rect) {
	v.mu.Lock()
	defer v.mu.Unlock()
	at = at.Intersect(cell.Rect{W: b.W, H: b.H})
	if v.tab != b.Tab || v.gen != b.Tab.Gen() {
		v.tab, v.gen, v.styles = b.Tab, b.Tab.Gen(), map[uint16]uint16{}
	}
	blank := cell.Cell{Rune: ' ', Width: 1}
	w := min(at.W, v.term.Width())
	for y := range at.H {
		row := b.Row(at.Y + y)[at.X : at.X+at.W]
		for x := range row {
			row[x] = blank
		}
		if y < v.term.Height() {
			v.term.RowInto(row[:w], y, b.Tab, &v.rows)
		}
		for x := range row {
			row[x].Style = v.style(row[x].Style)
		}
		b.Touch(at.Y + y)
	}
}

func (v *appView) style(id uint16) uint16 {
	to, ok := v.styles[id]
	if !ok {
		st := v.tab.StyleOf(id)
		if st.Bg.IsDefault() {
			st.Bg = v.ground
		}
		if st.Fg.IsDefault() {
			st.Fg = v.ink
		}
		to = v.tab.Style(st)
		v.styles[id] = to
	}
	return to
}

func (v *appView) Resize(cols, rows int) {
	v.mu.Lock()
	v.term.Resize(cols, rows)
	v.mu.Unlock()
	_ = v.pty.Resize(cols, rows)
}

func (v *appView) Mouse(m ui.Mouse) {
	at := vt.MouseClick{X: m.X, Y: m.Y}
	switch m.Button {
	case ui.Left:
		at.Button = vt.MouseLeft
	case ui.Middle:
		at.Button = vt.MouseMiddle
	case ui.Right:
		at.Button = vt.MouseRight
	case ui.WheelUp:
		at.Button = vt.MouseWheelUp
	case ui.WheelDown:
		at.Button = vt.MouseWheelDown
	}
	var ev vt.Mouse
	switch m.Action {
	case ui.Press:
		ev = at
	case ui.Release:
		ev = vt.MouseRelease(at)
	case ui.Motion:
		ev = vt.MouseMotion(at)
	case ui.Wheel:
		ev = vt.MouseWheel(at)
	default:
		return
	}
	v.mu.Lock()
	s := v.term.EncodeMouseEvent(ev)
	v.mu.Unlock()
	if s != "" {
		_, _ = v.pty.Write([]byte(s))
	}
}

func (v *appView) Ended() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.ended
}

func (v *appView) Close() {
	_ = v.pty.Close()
	for range 20 {
		if v.Ended() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	_ = v.cmd.Process.Kill()
}
