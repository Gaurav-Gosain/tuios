package session

import (
	"bufio"
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

func handoffTestOn() bool { return testknob.String("handoff") == "1" }

func registerHandoffTestVerbs() {
	if !handoffTestOn() {
		return
	}
	handoffTestOnce.Do(addHandoffTestVerbs)
}

var handoffTestOnce sync.Once

func addHandoffTestVerbs() { maps.Copy(verbRegistry(), handoffTestVerbs()) }

func handoffTestVerbs() map[string]verbEntry {
	return map[string]verbEntry{
		"test-handoff": {
			params: []verbParam{
				{Name: "binary", Type: "string"},
				{Name: "hold_ms", Type: "int"},
				{Name: "fork_in_window", Type: "bool"},
				{Name: "swap_in_window", Type: "[]string"},
				{Name: "swap_after_check", Type: "[]string"},
				{Name: "copy", Type: "bool"},
			},
			handler: (*Daemon).verbTestHandoff,
		},
		"test-handoff-stats": {
			handler: (*Daemon).verbTestHandoffStats,
		},
		"test-quiesce": {
			params: []verbParam{
				sessionParam, windowParam,
				{Name: "cycles", Type: "int"},
				{Name: "hold_ms", Type: "int"},
			},
			handler: (*Daemon).verbTestQuiesce,
		},
	}
}

func (d *Daemon) verbTestHandoff(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Binary         string   `json:"binary"`
		HoldMS         int      `json:"hold_ms"`
		ForkInWindow   bool     `json:"fork_in_window"`
		SwapInWindow   []string `json:"swap_in_window"`
		SwapAfterCheck []string `json:"swap_after_check"`
		Copy           bool     `json:"copy"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Binary == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, newVerbError(ErrVerbInternal, err.Error())
		}
		p.Binary = exe
	}
	req := handoffRequest{binary: p.Binary, holdAfterWrite: time.Duration(p.HoldMS) * time.Millisecond, copyRoute: p.Copy}
	if p.ForkInWindow {
		req.inWindow = func() {
			//tuios:allow-exec a test-only child that must not inherit the exposed descriptors
			go func() { _ = exec.Command("sleep", "20.4242").Start() }()
			time.Sleep(300 * time.Millisecond)
		}
	}
	for _, swap := range []struct {
		name  string
		pair  []string
		field *func()
	}{{"swap_in_window", p.SwapInWindow, &req.inWindow}, {"swap_after_check", p.SwapAfterCheck, &req.afterCheck}} {
		if swap.pair == nil {
			continue
		}
		if len(swap.pair) != 2 {
			return nil, invalidParam(swap.name, swap.name+" must be two folder paths")
		}
		*swap.field = swapFolders(swap.pair[0], swap.pair[1])
	}
	run, err := d.prepareHandoff(req)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, err.Error())
	}
	cs.takeover = func(*bufio.Reader) { _ = run.commit() }
	cs.abandon = run.callerLeft
	return map[string]any{"pid": os.Getpid(), "panes": run.panes, "manifest_bytes": run.manifestBytes}, nil
}

func swapFolders(a, b string) func() {
	return func() {
		for _, mv := range [][2]string{{a, a + ".swap"}, {b, a}, {a + ".swap", b}} {
			if err := os.Rename(mv[0], mv[1]); err != nil {
				LogError("test-handoff: swap %s and %s: %v", a, b, err)
				return
			}
		}
	}
}

func (d *Daemon) verbTestHandoffStats(_ *connState, _ json.RawMessage) (any, *verbError) {
	st := d.lastHandoff.Load()
	if st == nil {
		return map[string]any{"handoff": false}, nil
	}
	return map[string]any{"handoff": true, "stats": st}, nil
}

func (d *Daemon) verbTestQuiesce(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		Cycles  int    `json:"cycles"`
		HoldMS  int    `json:"hold_ms"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	pty, err := d.resolvePTYForTarget(sess, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	var read int64
	for range max(p.Cycles, 1) {
		ctx, cancel := context.WithTimeout(d.ctx, handoffQuiesceTimeout)
		err := pty.Quiesce(ctx)
		cancel()
		if err != nil {
			pty.Resume()
			return nil, newVerbError(ErrVerbInternal, err.Error())
		}
		before := pty.outputSeqNow()
		time.Sleep(time.Duration(p.HoldMS) * time.Millisecond)
		read += pty.outputSeqNow() - before
		pty.Resume()
	}
	return map[string]any{"cycles": max(p.Cycles, 1), "read_while_quiesced": read}, nil
}

func (p *PTY) outputSeqNow() int64 {
	p.outputMu.RLock()
	defer p.outputMu.RUnlock()
	return p.outputSeq
}
