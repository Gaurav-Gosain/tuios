package session

import (
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/charmbracelet/x/xpty"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"github.com/Gaurav-Gosain/tuios/internal/ring"
	"github.com/Gaurav-Gosain/tuios/internal/shellinteg"
)

func (s *Session) warmPool() *warmPool {
	if s.config == nil {
		return nil
	}
	return s.config.warm
}

func (s *Session) tiled() bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.state != nil && s.state.AutoTiling
}

func (sp ptySpawn) warmable() bool {
	return len(sp.command) == 0 && sp.host == "" && !sp.waitHost && sp.restored == nil &&
		sp.stdout == nil && len(sp.extraFiles) == 0
}

func (s *Session) openWarm(pool *warmPool, width, height int, sp ptySpawn, build func(tty string) *exec.Cmd) (paneIO, *exec.Cmd, *warmShell, error) {
	cold := build("")
	kind := shellinteg.WarmKind(cold.Path)
	if kind == "" {
		pty, cmd, err := ptyspawn.SpawnTTY(width, height, sp.cellWidth, sp.cellHeight, build, debugLog)
		return pty, cmd, nil, err
	}
	sixel := s.SixelAdvertised()
	rest := fmt.Sprintf("%dx%d|%s|%s|%s|%t", sp.cellWidth, sp.cellHeight, s.reportFgHex, s.reportBgHex, s.reportPalHex, sixel)
	key := warmKey(cold, warmAnswers(width, height, rest))
	if _, _, cut := pool.rcReadsCut(kind, cold.Env); cut {
		pool.dropKey(key)
		pty, cmd, err := ptyspawn.SpawnTTY(width, height, sp.cellWidth, sp.cellHeight, build, debugLog)
		return pty, cmd, nil, err
	}
	tpl := warmTemplate{
		answer: true,
		cmd:    cold, kind: kind, w: width, h: height,
		cellWidth: sp.cellWidth, cellHeight: sp.cellHeight,
		scrollback: s.scrollbackLines(),
		setUp:      warmSetUp(sp.cellWidth, sp.cellHeight, s.reportFg, s.reportBg, s.reportPal, sixel),
		skip:       s.warmNeedsHint,
	}
	for {
		ws := pool.take(key)
		if ws == nil {
			break
		}
		if err := ws.hand(cold.Env, width, height, sp.cellWidth, sp.cellHeight); err != nil {
			debugLog("[WARM] %v", err)
			ws.discard()
			continue
		}
		debugLog("[WARM] pane took warm shell pid %d", ws.cmd.Process.Pid)
		s.refillWarm(pool, tpl, rest, pool.refillAfter)
		return ws.pty, ws.cmd, ws, nil
	}
	pty, cmd, err := ptyspawn.SpawnTTY(width, height, sp.cellWidth, sp.cellHeight, build, debugLog)
	if err == nil {
		s.refillWarm(pool, tpl, rest, pool.firstFillAfter)
	}
	return pty, cmd, nil, err
}

func warmAnswers(cols, rows int, rest string) string {
	return fmt.Sprintf("%dx%d|%s", cols, rows, rest)
}

type warmNext struct {
	mu         sync.Mutex
	hinted     bool
	cols, rows int
	pool       *warmPool
	tpl        warmTemplate
	rest       string
	key        string
}

func (s *Session) warmNeedsHint() bool {
	s.warmNext.mu.Lock()
	hinted := s.warmNext.hinted
	s.warmNext.mu.Unlock()
	return !hinted && s.tiled()
}

func (s *Session) refillWarm(pool *warmPool, tpl warmTemplate, rest string, delay time.Duration) {
	n := &s.warmNext
	n.mu.Lock()
	n.pool, n.tpl, n.rest = pool, tpl, rest
	if n.hinted && n.cols > 0 && n.rows > 0 {
		tpl.w, tpl.h = n.cols, n.rows
		delay = warmHintSettle
	}
	key := warmKey(tpl.cmd, warmAnswers(tpl.w, tpl.h, rest))
	old := n.key
	n.key = key
	n.mu.Unlock()
	if old != "" && old != key {
		pool.dropKey(old)
	}
	pool.want(key, tpl, delay)
}

func (s *Session) setWarmHint(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	n := &s.warmNext
	n.mu.Lock()
	n.hinted = true
	if cols == n.cols && rows == n.rows {
		n.mu.Unlock()
		return
	}
	n.cols, n.rows = cols, rows
	pool, tpl, rest := n.pool, n.tpl, n.rest
	n.mu.Unlock()
	if pool == nil || tpl.cmd == nil {
		return
	}
	s.refillWarm(pool, tpl, rest, warmHintSettle)
}

func (p *PTY) seedWarmOutput(ws *warmShell, width, height int) {
	p.outputMu.Lock()
	defer p.outputMu.Unlock()
	p.resizeMarks = append(p.resizeMarks[:0], resizeMark{seq: 0, width: ws.w, height: ws.h})
	if len(ws.raw) > 0 {
		if p.output == nil {
			p.output = ring.NewBytes(outputRingMax)
		}
		p.output.Write(ws.raw)
		p.outputSeq += int64(len(ws.raw))
	}
	if width != ws.w || height != ws.h {
		p.resizeMarks = append(p.resizeMarks, resizeMark{seq: p.outputSeq, width: width, height: height})
	}
	p.terminalMu.Lock()
	p.vtSeq = p.outputSeq
	p.terminalMu.Unlock()
	file := ws.envFile
	exit := p.onExit
	p.onExit = func(ptyID string) {
		_ = os.Remove(file)
		if exit != nil {
			exit(ptyID)
		}
	}
	ws.raw = nil
}

func (p *warmPool) openHosted(width, height int, build func() *exec.Cmd) (xpty.Pty, *exec.Cmd, *warmShell, error) {
	cold := build()
	kind := shellinteg.WarmKind(cold.Path)
	if kind == "" {
		pty, cmd, err := ptyspawn.Spawn(width, height, build, debugLog)
		return pty, cmd, nil, err
	}
	key := warmKey(cold, fmt.Sprintf("hosted|%dx%d", width, height))
	if _, _, cut := p.rcReadsCut(kind, cold.Env); cut {
		p.dropKey(key)
		pty, cmd, err := ptyspawn.Spawn(width, height, build, debugLog)
		return pty, cmd, nil, err
	}
	tpl := warmTemplate{answer: true, cmd: cold, kind: kind, w: width, h: height, setUp: warmSetUp(0, 0, nil, nil, [16]color.Color{}, false)}
	for {
		ws := p.take(key)
		if ws == nil {
			break
		}
		if err := ws.hand(cold.Env, width, height, 0, 0); err != nil {
			debugLog("[WARM] %v", err)
			ws.discard()
			continue
		}
		p.want(key, tpl, p.refillAfter)
		return ws.pty, ws.cmd, ws, nil
	}
	pty, cmd, err := ptyspawn.Spawn(width, height, build, debugLog)
	if err == nil {
		p.want(key, tpl, p.firstFillAfter)
	}
	return pty, cmd, nil, err
}
