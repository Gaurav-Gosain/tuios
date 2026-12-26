package session

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

type interruptStep struct {
	key    string
	follow bool
}

func planInterrupt(reg *harness.Registry, id string, reported, screen AgentState, footer string) interruptStep {
	if reported != AgentStateWorking || screen != AgentStateWorking {
		return interruptStep{}
	}
	key, follow := reg.InterruptKey(id, footer)
	return interruptStep{key, follow}
}

func (d *Daemon) interruptStep(pty *PTY, w WindowState) interruptStep {
	reg := d.agentMatcher.registry
	lines := pty.tailText(reg.ScreenLines(w.AgentHarness))
	v, _ := screenVerdictOn(lines, w.AgentHarness, reg)
	return planInterrupt(reg, w.AgentHarness, w.AgentState, v.state, strings.Join(lines[max(0, len(lines)-2):], "\n"))
}

type terminalStop struct {
	follow    func() *verbError
	confirmed func() bool
}

func (d *Daemon) interruptTerminal(pty *PTY, w WindowState, check func() *verbError) (terminalStop, *verbError) {
	pty.deliveryHold.wait()
	press := func(step interruptStep) *verbError {
		data := []byte(step.key)
		_, err := pty.writeNow(data, func() *verbError {
			if ve := check(); ve != nil {
				return ve
			}
			if d.interruptStep(pty, w) != step {
				return inputHeld("the interrupt hint changed")
			}
			return nil
		}, func() { d.noteTyped(pty, data) })
		if err != nil {
			return ptyWriteError(err)
		}
		return nil
	}
	var stop terminalStop
	if m := d.agentMatcher.registry.Lookup(w.AgentHarness); m != nil && m.Input.QueuedPrompt != "" {
		_, rows := pty.Size()
		if watch := m.Input.WatchInterrupt(pty.tailText(rows)); watch != nil {
			stop.confirmed = func() bool { return watch(pty.tailText(rows)) }
		}
	}
	follow, ve := interruptSequence(func() interruptStep { return d.interruptStep(pty, w) }, press)
	stop.follow = follow
	return stop, ve
}

func interruptSequence(read func() interruptStep, press func(interruptStep) *verbError) (func() *verbError, *verbError) {
	first := read()
	if first.key == "" {
		return nil, inputHeld("the pane shows no supported way to stop the turn")
	}
	if ve := press(first); ve != nil || !first.follow {
		return nil, ve
	}
	until := time.Now().Add(1200 * time.Millisecond)
	return func() *verbError {
		if time.Now().After(until) {
			return nil
		}
		next := read()
		if next.key != first.key {
			until = time.Time{}
			return nil
		}
		if next.follow {
			return nil
		}
		until = time.Time{}
		return press(next)
	}, nil
}
