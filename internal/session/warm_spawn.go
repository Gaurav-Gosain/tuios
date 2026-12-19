package session

import (
	"fmt"
	"image/color"
	"os"
	"os/exec"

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
	if kind == "" || s.tiled() {
		pty, cmd, err := ptyspawn.SpawnTTY(width, height, sp.cellWidth, sp.cellHeight, build, debugLog)
		return pty, cmd, nil, err
	}
	sixel := s.SixelAdvertised()
	answers := fmt.Sprintf("%dx%d|%dx%d|%s|%s|%s|%t", width, height, sp.cellWidth, sp.cellHeight, s.reportFgHex, s.reportBgHex, s.reportPalHex, sixel)
	key := warmKey(cold, answers)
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
		skip:       s.tiled,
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
		pool.want(key, tpl, pool.refillAfter)
		return ws.pty, ws.cmd, ws, nil
	}
	pty, cmd, err := ptyspawn.SpawnTTY(width, height, sp.cellWidth, sp.cellHeight, build, debugLog)
	if err == nil {
		pool.want(key, tpl, pool.firstFillAfter)
	}
	return pty, cmd, nil, err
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
