//go:build !windows

package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/sockpath"
)

const (
	rexWatchSettle = 100 * time.Millisecond
	rexDetachWait  = 2 * time.Second
	rexViewSuffix  = ".fifo"
	rexPaneSuffix  = ".pane"
	rexPaneSettle  = 300 * time.Millisecond
	rexRecheck     = time.Second
	rexRechecks    = 3
)

type rexPaneRef struct {
	Session  string `json:"session"`
	Window   string `json:"window"`
	Server   string `json:"server,omitempty"`
	Instance string `json:"instance"`
}

func rexPanePath(view string) string {
	return strings.TrimSuffix(view, rexViewSuffix) + rexPaneSuffix
}

func rexInstance(e rexEnv) string {
	out, ok := rexCall(e, "server.status", "{}")
	if !ok {
		return ""
	}
	var st struct {
		Instance string `json:"instance_id"`
	}
	if jsonx.Unmarshal(out, &st) != nil {
		return ""
	}
	return st.Instance
}

func (v *paneView) writeRexPane() {
	inst := rexInstance(v.rex)
	if inst == "" {
		return
	}
	raw, err := jsonx.Marshal(rexPaneRef{Session: v.session, Window: v.window, Server: serverscope.Name(), Instance: inst})
	if err != nil {
		return
	}
	v.paneMu.Lock()
	defer v.paneMu.Unlock()
	if !v.paneDone {
		_ = os.WriteFile(rexPanePath(v.rexView), raw, 0o600)
	}
}

func (v *paneView) forgetRexPane(keep bool) {
	v.paneMu.Lock()
	defer v.paneMu.Unlock()
	v.paneDone = true
	if !keep {
		_ = os.Remove(rexPanePath(v.rexView))
	}
}

func (v *paneView) dropRexView() {
	if v.rexView == "" {
		return
	}
	_ = os.Remove(v.rexView)
	v.forgetRexPane(v.keepPane.Load())
}

func rexViewsRoot() string {
	return filepath.Join(sockpath.BaseDir(), "rex-views")
}

func rexViewDir() string {
	sum := sha256.Sum256([]byte(os.Getenv("REX_SERVER")))
	return filepath.Join(rexViewsRoot(), hex.EncodeToString(sum[:8]))
}

func validRexBlock(block string) bool {
	id, ok := strings.CutPrefix(block, "block:")
	if !ok || id == "" {
		return false
	}
	for _, r := range id {
		if !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

func (v *paneView) rexViewPath() string {
	if !v.own || v.host != "" || !validRexBlock(v.rex.block) {
		return ""
	}
	return filepath.Join(rexViewDir(), v.rex.block+"."+strconv.Itoa(os.Getpid())+rexViewSuffix)
}

func (v *paneView) watchRexClose(leave func()) {
	if v.rexView == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(v.rexView), 0o700); err != nil {
		return
	}
	_ = os.Remove(v.rexView)
	if syscall.Mkfifo(v.rexView, 0o600) != nil {
		return
	}
	f, err := os.OpenFile(v.rexView, os.O_RDWR, 0)
	if err != nil {
		_ = os.Remove(v.rexView)
		return
	}
	go v.readRexNudges(f, leave)
	go v.writeRexPane()
	startRexWatch(filepath.Dir(v.rexView))
}

func (v *paneView) readRexNudges(f *os.File, leave func()) {
	buf := make([]byte, 16)
	for {
		n, err := f.Read(buf)
		if err != nil {
			return
		}
		for _, b := range buf[:n] {
			switch b {
			case 'd':
				v.detached.Store(true)
				_ = os.Remove(v.rexView)
				v.forgetRexPane(false)
				_ = f.Close()
				return
			case 'c':
				if !v.detached.Load() && !v.ending.Load() && v.blockClosedOnPurpose() {
					leave()
				}
			}
		}
	}
}

func startRexWatch(dir string) {
	lock, err := os.OpenFile(filepath.Join(dir, "watch.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return
	}
	busy := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
	_ = lock.Close()
	if busy {
		return
	}
	bin, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(bin, "pane-view", "--rex-watch")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

func runRexWatch() error {
	dir := rexViewDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "watch.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return nil
	}
	e := rexEnv{bin: os.Getenv("REX_BIN_DIR")}
	rex := rexProgram(e)
	if rex == "" {
		return errfmt.Errorf("rex is not on PATH")
	}
	cmd := exec.Command(rex, "--autostart=false", "events", "--all", "--json")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	nudge := make(chan struct{}, 1)
	poke := func() {
		select {
		case nudge <- struct{}{}:
		default:
		}
	}
	go func() {
		tries := 0
		for range nudge {
			time.Sleep(rexWatchSettle)
			select {
			case <-nudge:
			default:
			}
			keep, again := sweepRexViews(dir, e)
			if !keep {
				_ = cmd.Process.Kill()
				return
			}
			if !again {
				tries = 0
			} else if tries < rexRechecks {
				tries++
				time.AfterFunc(rexRecheck, poke)
			}
		}
	}()
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		if rexViewEvent(sc.Bytes()) {
			poke()
		}
	}
	return sc.Err()
}

func rexViewEvent(line []byte) bool {
	var ev struct {
		Type    string `json:"type"`
		Payload struct {
			Event struct {
				Type string `json:"type"`
			} `json:"event"`
		} `json:"payload"`
	}
	if jsonx.Unmarshal(line, &ev) != nil {
		return false
	}
	if ev.Type != "session_event" {
		return ev.Type == "session_destroyed" || ev.Type == "session_removed"
	}
	switch ev.Payload.Event.Type {
	case "session_view_changed", "window_closed", "block_closed", "session_destroyed":
		return true
	}
	return false
}

type rexView struct {
	path, block string
	dead        bool
	pane        rexPaneRef
}

func listRexViews(dir string) []rexView {
	entries, _ := os.ReadDir(dir)
	var views []rexView
	live := map[string]bool{}
	for _, en := range entries {
		base, ok := strings.CutSuffix(en.Name(), rexViewSuffix)
		if !ok {
			continue
		}
		i := strings.LastIndexByte(base, '.')
		if i <= 0 || !validRexBlock(base[:i]) {
			continue
		}
		path := filepath.Join(dir, en.Name())
		if nudgeRexView(path, 0) != nil {
			continue
		}
		views = append(views, rexView{path: path, block: base[:i]})
		live[base] = true
	}
	for _, en := range entries {
		base, ok := strings.CutSuffix(en.Name(), rexPaneSuffix)
		if !ok || live[base] {
			continue
		}
		i := strings.LastIndexByte(base, '.')
		path := filepath.Join(dir, en.Name())
		raw, err := os.ReadFile(path)
		var pane rexPaneRef
		if i <= 0 || !validRexBlock(base[:i]) || err != nil || jsonx.Unmarshal(raw, &pane) != nil {
			_ = os.Remove(path)
			continue
		}
		views = append(views, rexView{path: path, block: base[:i], dead: true, pane: pane})
	}
	return views
}

func closeRexPanes(dead []rexView, e rexEnv) {
	time.Sleep(rexPaneSettle)
	inst := rexInstance(e)
	if inst == "" {
		return
	}
	for _, d := range dead {
		if d.pane.Instance == inst && d.pane.Window != "" && serverscope.Apply(d.pane.Server) == nil {
			_, _ = localVerb("close-window", map[string]any{"session": d.pane.Session, "window": d.pane.Window}, 3*time.Second, false)
		}
		_ = os.Remove(d.path)
	}
}

func sweepRexViews(dir string, e rexEnv) (keep, again bool) {
	views := listRexViews(dir)
	if len(views) == 0 {
		return false, false
	}
	var queries []string
	seen := map[string]bool{}
	for _, v := range views {
		if !seen[v.block] {
			seen[v.block] = true
			queries = append(queries, v.block)
		}
	}
	args, _ := jsonx.Marshal(map[string]any{"kinds": []string{"session"}, "queries": queries})
	out, ok := rexCall(e, "target.resolve", string(args))
	if !ok {
		return true, false
	}
	var res struct {
		Results []struct {
			Query  string `json:"query"`
			Status string `json:"status"`
		} `json:"results"`
	}
	if jsonx.Unmarshal(out, &res) != nil {
		return true, false
	}
	gone := map[string]bool{}
	for _, r := range res.Results {
		if r.Status == "not_found" {
			gone[r.Query] = true
		}
	}
	var dead []rexView
	for _, v := range views {
		switch {
		case !gone[v.block]:
		case v.dead:
			dead = append(dead, v)
		default:
			_ = nudgeRexView(v.path, 'c')
			again = true
		}
	}
	if len(dead) > 0 {
		closeRexPanes(dead, e)
	}
	return true, again
}

func nudgeRexView(path string, b byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ENXIO) {
			_ = os.Remove(path)
		}
		return err
	}
	defer f.Close()
	if b == 0 {
		return nil
	}
	_, err = f.Write([]byte{b})
	return err
}

func runRexDetach(block string) error {
	if !validRexBlock(block) {
		return errfmt.Errorf("--rex-detach takes a Rex block id, such as block:01a2..., not %q", block)
	}
	paths, _ := filepath.Glob(filepath.Join(rexViewsRoot(), "*", block+".*"+rexViewSuffix))
	detached := 0
	for _, p := range paths {
		if nudgeRexView(p, 'd') != nil {
			continue
		}
		deadline := time.Now().Add(rexDetachWait)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(p); err != nil {
				detached++
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if detached == 0 {
		return errfmt.Errorf("no tuios pane-view that owns its pane runs in block %s", block)
	}
	fmt.Println(detached)
	return nil
}
