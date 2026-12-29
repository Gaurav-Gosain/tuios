package session

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	"github.com/charmbracelet/x/xpty"
	"tuios.dev/progresume"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"github.com/Gaurav-Gosain/tuios/internal/scrollclear"
	"github.com/Gaurav-Gosain/tuios/internal/shellinteg"
)

const (
	warmMaxKeys        = 2
	warmMaxShells      = 8
	warmRawMax         = 256 << 10
	warmRefillAfter    = 150 * time.Millisecond
	warmFirstFillAfter = 750 * time.Millisecond
	warmHintSettle     = 400 * time.Millisecond
	warmReadyWait      = 500 * time.Millisecond
)

var errWarmUnusable = errors.New("warm shell unusable")

var warmSupported = runtime.GOOS != "windows" && runtime.GOOS != "js"

type warmShell struct {
	key     string
	kind    string
	pty     xpty.Pty
	cmd     *exec.Cmd
	env     []string
	envFile string
	term    vt.Terminal
	w, h    int
	gate    *readGate
	done    chan struct{}
	raw     []byte
	events  []func(vt.Callbacks)
	dead    bool
	over    bool
}

const warmMaxEvents = 256

func (ws *warmShell) record() vt.Callbacks {
	add := func(ev func(vt.Callbacks)) {
		if len(ws.events) < warmMaxEvents {
			ws.events = append(ws.events, ev)
		}
	}
	return vt.Callbacks{
		Title: func(t string) {
			add(func(c vt.Callbacks) {
				if c.Title != nil {
					c.Title(t)
				}
			})
		},
		ExplicitIconName: func(n string) {
			add(func(c vt.Callbacks) {
				if c.ExplicitIconName != nil {
					c.ExplicitIconName(n)
				}
			})
		},
		AltScreen: func(on bool) {
			add(func(c vt.Callbacks) {
				if c.AltScreen != nil {
					c.AltScreen(on)
				}
			})
		},
		WorkingDirectory: func(raw string) {
			add(func(c vt.Callbacks) {
				if c.WorkingDirectory != nil {
					c.WorkingDirectory(raw)
				}
			})
		},
		SemanticMark: func(m vt.SemanticMarker) {
			add(func(c vt.Callbacks) {
				if c.SemanticMark != nil {
					c.SemanticMark(m)
				}
			})
		},
	}
}

func (ws *warmShell) replay(c vt.Callbacks) {
	for _, ev := range ws.events {
		ev(c)
	}
	ws.events = nil
}

type warmTemplate struct {
	answer                bool
	cmd                   *exec.Cmd
	kind                  string
	w, h                  int
	cellWidth, cellHeight int
	scrollback            int
	setUp                 func(vt.Terminal)
	skip                  func() bool
}

type warmPool struct {
	mu      sync.Mutex
	size    int
	dir     string
	shells  map[string][]*warmShell
	filling map[string]int
	recent  []string
	closed  bool
	delayed map[string]*time.Timer
	rc      map[string]warmRCScan
	told    map[string]string

	refillAfter, firstFillAfter time.Duration
}

func newWarmPool() *warmPool {
	return &warmPool{
		shells:         make(map[string][]*warmShell),
		filling:        make(map[string]int),
		delayed:        make(map[string]*time.Timer),
		refillAfter:    warmRefillAfter,
		firstFillAfter: warmFirstFillAfter,
	}
}

func (p *warmPool) setDir(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dir = dir
}

func (p *warmPool) setSize(n int) {
	n = max(0, min(n, warmMaxShells))
	if !warmSupported {
		n = 0
	}
	p.mu.Lock()
	p.size = n
	var drop []*warmShell
	for key, list := range p.shells {
		if len(list) > n {
			drop = append(drop, list[n:]...)
			p.shells[key] = list[:n]
		}
	}
	p.mu.Unlock()
	for _, ws := range drop {
		ws.discard()
	}
}

func (p *warmPool) enabled() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.size > 0 && !p.closed && p.dir != ""
}

func (p *warmPool) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.closed = true
	var drop []*warmShell
	for key, list := range p.shells {
		drop = append(drop, list...)
		delete(p.shells, key)
	}
	for key, t := range p.delayed {
		t.Stop()
		delete(p.delayed, key)
	}
	p.mu.Unlock()
	var wg sync.WaitGroup
	for _, ws := range drop {
		wg.Go(func() { ws.discardAndWait(time.Second) })
	}
	wg.Wait()
}

func (p *warmPool) reopen() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = false
}

func (p *warmPool) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, list := range p.shells {
		n += len(list)
	}
	return n
}

func (p *warmPool) take(key string) *warmShell {
	deadline := time.Now().Add(warmReadyWait)
	for {
		p.mu.Lock()
		list := p.shells[key]
		starting := p.filling[key] > 0
		if p.closed || len(list) == 0 && !starting {
			p.mu.Unlock()
			return nil
		}
		if len(list) == 0 || !list[0].ready() {
			p.mu.Unlock()
			if time.Now().After(deadline) {
				return nil
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		ws := list[0]
		p.shells[key] = list[1:]
		p.mu.Unlock()
		if ws.stop() {
			return ws
		}
		ws.discard()
	}
}

func (p *warmPool) remove(ws *warmShell) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := p.shells[ws.key]
	i := slices.Index(list, ws)
	if i < 0 {
		return false
	}
	p.shells[ws.key] = slices.Delete(list, i, i+1)
	return true
}

func (p *warmPool) want(key string, tpl warmTemplate, delay time.Duration) {
	p.mu.Lock()
	if p.closed || p.size == 0 || p.dir == "" {
		p.mu.Unlock()
		return
	}
	p.recent = append(sortx.DeleteFunc(p.recent, func(k string) bool { return k == key }), key)
	var drop []*warmShell
	for len(p.recent) > warmMaxKeys {
		old := p.recent[0]
		p.recent = p.recent[1:]
		drop = append(drop, p.shells[old]...)
		delete(p.shells, old)
		if t := p.delayed[old]; t != nil {
			t.Stop()
			delete(p.delayed, old)
		}
	}
	missing := p.size - len(p.shells[key]) - p.filling[key]
	if missing > 0 && p.delayed[key] == nil {
		p.delayed[key] = time.AfterFunc(delay, func() { p.fill(key, tpl) })
	}
	p.mu.Unlock()
	for _, ws := range drop {
		ws.discard()
	}
}

func (p *warmPool) fill(key string, tpl warmTemplate) {
	for {
		p.mu.Lock()
		delete(p.delayed, key)
		if p.closed || !slices.Contains(p.recent, key) || len(p.shells[key])+p.filling[key] >= p.size {
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
		if tpl.skip != nil && tpl.skip() {
			return
		}
		if _, _, cut := p.rcReadsCut(tpl.kind, tpl.cmd.Env); cut {
			return
		}
		p.mu.Lock()
		if p.closed || len(p.shells[key])+p.filling[key] >= p.size {
			p.mu.Unlock()
			return
		}
		p.filling[key]++
		dir := p.dir
		p.mu.Unlock()

		ws, err := startWarmShell(key, tpl, dir)

		p.mu.Lock()
		p.filling[key]--
		keep := err == nil && !p.closed && slices.Contains(p.recent, key) && len(p.shells[key]) < p.size
		if keep {
			p.shells[key] = append(p.shells[key], ws)
			if ws.gate != nil {
				go ws.read(p)
			}
		}
		p.mu.Unlock()
		if err != nil {
			debugLog("[WARM] could not start a warm shell: %v", err)
			return
		}
		if !keep {
			if ws.gate != nil {
				ws.gate.close()
				close(ws.done)
			}
			ws.discard()
			return
		}
	}
}

func startWarmShell(key string, tpl warmTemplate, dir string) (*warmShell, error) {
	envFile := filepath.Join(dir, randomWarmName())
	base := cloneCmd(tpl.cmd)
	base.Env = sortx.DeleteFunc(slices.Clone(base.Env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return warmIdentityVar(k) || k == envvars.PaneTTY
	})
	if !shellinteg.Warm(base, envFile) {
		return nil, errWarmUnusable
	}
	var env []string
	pty, cmd, err := ptyspawn.SpawnTTY(tpl.w, tpl.h, tpl.cellWidth, tpl.cellHeight, func(tty string) *exec.Cmd {
		c := cloneCmd(base)
		if tty != "" {
			c.Env = append(c.Env, envvars.PaneTTY+"="+tty)
		}
		env = c.Env
		return c
	}, debugLog)
	if err != nil {
		return nil, err
	}
	panescope.Place(cmd.Process.Pid, debugLog)
	ws := &warmShell{
		key: key, kind: tpl.kind, pty: pty, cmd: cmd, env: env, envFile: envFile,
		w: tpl.w, h: tpl.h, done: make(chan struct{}),
	}
	if !tpl.answer {
		close(ws.done)
		return ws, nil
	}
	ws.term = vt.NewWithScrollback(tpl.w, tpl.h, tpl.scrollback)
	if tpl.setUp != nil {
		tpl.setUp(ws.term)
	}
	ws.term.SetCallbacks(ws.record())
	ws.gate = newReadGate(pty)
	if ws.gate == nil {
		close(ws.done)
		ws.discard()
		return nil, errWarmUnusable
	}
	return ws, nil
}

func (ws *warmShell) read(p *warmPool) {
	defer close(ws.done)
	defer ws.gate.close()
	var buf [16 << 10]byte
	for {
		ready, err := ws.gate.wait(ws.pty)
		if err != nil || !ready {
			if err != nil {
				ws.dead = true
				if p.remove(ws) {
					go ws.discard()
				}
			}
			return
		}
		n, err := ws.pty.Read(buf[:])
		if err != nil {
			ws.dead = true
			if p.remove(ws) {
				go ws.discard()
			}
			return
		}
		ws.raw = append(ws.raw, buf[:n]...)
		_, _ = ws.term.Write(buf[:n])
		if resp := ws.term.TakeResponses(); len(resp) > 0 {
			_, _ = ws.pty.Write(resp)
		}
		if len(ws.raw) > warmRawMax {
			ws.over = true
			if p.remove(ws) {
				go ws.discard()
			}
			return
		}
	}
}

func (ws *warmShell) stop() bool {
	if ws.gate != nil {
		ws.gate.wake()
	}
	<-ws.done
	return !ws.dead && !ws.over && processAlive(ws.cmd.Process.Pid)
}

func (ws *warmShell) discard() {
	ws.release()
	if ws.cmd != nil && ws.cmd.Process != nil {
		go func() { _ = ws.cmd.Wait() }()
	}
}

func (ws *warmShell) discardAndWait(wait time.Duration) {
	ws.release()
	if ws.cmd == nil || ws.cmd.Process == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_ = ws.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(wait):
		_ = ws.cmd.Process.Kill()
		<-done
	}
}

func (ws *warmShell) release() {
	select {
	case <-ws.done:
	default:
		if ws.gate != nil {
			ws.gate.wake()
		}
		<-ws.done
	}
	if ws.cmd != nil && ws.cmd.Process != nil {
		hangUpWarm(ws.cmd.Process.Pid)
	}
	_ = ws.pty.Close()
	_ = os.Remove(ws.envFile)
	_ = os.Remove(ws.envFile + warmReadySuffix)
}

const warmReadySuffix = ".ready"

func (ws *warmShell) ready() bool {
	_, err := os.Stat(ws.envFile + warmReadySuffix)
	return err == nil
}

func (ws *warmShell) hand(want []string, w, h, cellWidth, cellHeight int) error {
	_ = os.Remove(ws.envFile + warmReadySuffix)
	set, unset := warmEnvDiff(ws.env, want)
	if err := atomicfile.Write(ws.envFile, shellinteg.WarmScript(ws.kind, set, unset), 0o600, false); err != nil {
		return errfmt.Errorf("writing the warm shell's variables: %w", err)
	}
	if ws.term != nil && (w != ws.w || h != ws.h) {
		ws.term.Resize(w, h)
	}
	if setter, ok := ws.pty.(ptyspawn.WinsizeSetter); ok {
		xp, yp := 0, 0
		if cellWidth > 0 && cellHeight > 0 {
			xp, yp = w*cellWidth, h*cellHeight
		}
		_ = setter.SetWinsize(w, h, xp, yp)
	} else {
		_ = ws.pty.Resize(w, h)
	}
	signalTake(ws.cmd.Process.Pid, ws.kind)
	return nil
}

func warmIdentityVar(k string) bool {
	switch k {
	case envvars.PaneID, envvars.WindowID, envvars.PaneToken, envvars.PaneGrants, envvars.UISocket,
		envvars.Session, envvars.SessionRemote, envvars.Restored, progresume.TokenEnv:
		return true
	}
	return strings.HasPrefix(k, "HERDR_")
}

func warmEnvDiff(have, want []string) (set, unset []string) {
	own := func(k string) bool {
		return k == envvars.PaneTTY || k == shellinteg.WarmEnv || k == shellinteg.NoMarksEnv ||
			k == shellinteg.ZDOTDIREnv || k == "ZDOTDIR" || k == shellinteg.BashLoginEnv
	}
	haveMap := make(map[string]string, len(have))
	for _, kv := range have {
		k, v, _ := strings.Cut(kv, "=")
		haveMap[k] = v
	}
	wantMap := make(map[string]string, len(want))
	for _, kv := range want {
		k, v, _ := strings.Cut(kv, "=")
		wantMap[k] = v
	}
	for _, kv := range want {
		k, v, _ := strings.Cut(kv, "=")
		if own(k) {
			continue
		}
		if old, ok := haveMap[k]; !ok || old != v {
			set = append(set, kv)
		}
	}
	for _, kv := range have {
		k, _, _ := strings.Cut(kv, "=")
		if own(k) {
			continue
		}
		if _, ok := wantMap[k]; !ok {
			unset = append(unset, k)
		}
	}
	return set, unset
}

func warmKey(cmd *exec.Cmd, answers string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%q\x00%s\x00%s\x00", cmd.Path, cmd.Args, cmd.Dir, answers)
	env := make([]string, 0, len(cmd.Env))
	for _, kv := range cmd.Env {
		k, _, _ := strings.Cut(kv, "=")
		if warmIdentityVar(k) || k == envvars.PaneTTY {
			continue
		}
		env = append(env, kv)
	}
	slices.Sort(env)
	for _, kv := range env {
		h.Write([]byte(kv))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func cloneCmd(c *exec.Cmd) *exec.Cmd {
	//tuios:allow-exec a copy of a pane command ptyspawn starts
	out := exec.Command(c.Path)
	out.Path = c.Path
	out.Args = slices.Clone(c.Args)
	out.Env = slices.Clone(c.Env)
	out.Dir = c.Dir
	return out
}

func warmDirFor(socket string) (string, error) {
	if socket == "" {
		return "", errors.New("the daemon has no socket path")
	}
	dir := filepath.Join(filepath.Dir(socket), "warm-"+filepath.Base(socket))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", errfmt.Errorf("making the warm shell folder: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // a folder needs its search bit, and 0700 is private
		return "", errfmt.Errorf("making the warm shell folder private: %w", err)
	}
	if old, err := filepath.Glob(filepath.Join(dir, "warm-*.env*")); err == nil {
		for _, f := range old {
			_ = os.Remove(f)
		}
	}
	return dir, nil
}

func randomWarmName() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "warm-" + hex.EncodeToString(b[:]) + ".env"
}

func warmSetUp(cellWidth, cellHeight int, fg, bg color.Color, pal [16]color.Color, sixel bool) func(vt.Terminal) {
	return func(t vt.Terminal) {
		t.SetSixelAdvertised(func() bool { return sixel })
		scrollclear.Apply(t)
		if ptyspawn.HostIsConPTY() {
			t.DisableKittyKeyboardProtocol()
		}
		if cellWidth > 0 && cellHeight > 0 {
			t.SetCellSize(cellWidth, cellHeight)
		}
		if fg != nil || bg != nil {
			t.SetReportColors(fg, bg, pal)
		}
	}
}
