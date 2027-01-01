package session

import (
	"runtime/debug"
	"time"
)

const (
	inputStepAside = 25 * time.Millisecond
	inputWaitMax   = 1 << 20
)

func stepAside(f func()) (done bool) {
	over := make(chan struct{})
	go func() {
		defer close(over)
		f()
	}()
	return doneIn(over, inputStepAside)
}

func doneIn(done <-chan struct{}, limit time.Duration) bool {
	late := time.NewTimer(limit)
	defer late.Stop()
	select {
	case <-done:
		return true
	case <-late.C:
		return false
	}
}

type inputLine struct {
	waiting []func()
	bytes   int
}

func (d *Daemon) takeInput(cs *connState, msg *Message) error {
	sessionID := cs.currentSessionID()
	ptyID, _, err := ParseBinaryPTYMessage(msg.Payload)
	if err != nil || ptyID == "" || sessionID == "" {
		return d.handleInput(cs, msg)
	}
	write := func() { _ = d.inputTo(cs, sessionID, msg) }
	cs.inputMu.Lock()
	if msg.ReqID != 0 {
		cs.pingPane = ptyID
	}
	if line := cs.inputLines[ptyID]; line != nil {
		full := line.bytes > 0 && line.bytes+len(msg.Payload) > inputWaitMax
		if !full {
			line.waiting = append(line.waiting, write)
			line.bytes += len(msg.Payload)
		}
		cs.inputMu.Unlock()
		if full {
			_ = d.replyError(cs, msg, ErrCodeBusy, "refused: "+errPaneInputBusy.Error()+". Try again.")
		}
		return nil
	}
	line := &inputLine{}
	if cs.inputLines == nil {
		cs.inputLines = map[string]*inputLine{}
	}
	cs.inputLines[ptyID] = line
	cs.inputMu.Unlock()

	first := make(chan struct{})
	go cs.runInputLine(ptyID, line, write, first)
	doneIn(first, inputStepAside)
	return nil
}

func (cs *connState) runInputLine(ptyID string, line *inputLine, write func(), first chan struct{}) {
	defer func() {
		if r := recover(); r != nil {
			logPrintf("PANIC writing the input of %s: %v\n%s", cs.clientID, r, debug.Stack())
			cs.drop()
			cs.inputMu.Lock()
			cs.endInputLine(ptyID)
			cs.inputMu.Unlock()
		}
	}()
	write()
	for {
		cs.inputMu.Lock()
		next := line.waiting
		line.waiting, line.bytes = nil, 0
		if len(next) == 0 {
			cs.endInputLine(ptyID)
		}
		cs.inputMu.Unlock()
		if first != nil {
			close(first)
			first = nil
		}
		if len(next) == 0 {
			return
		}
		for _, f := range next {
			if cs.open() || cs.inputsKept.Load() {
				f()
			}
		}
	}
}

func (cs *connState) endInputLine(ptyID string) {
	delete(cs.inputLines, ptyID)
	if cs.inputsDone != nil && len(cs.inputLines) == 0 {
		close(cs.inputsDone)
		cs.inputsDone = nil
	}
}

func (cs *connState) open() bool {
	select {
	case <-cs.done:
		return false
	default:
		return true
	}
}

func (cs *connState) afterPaste(reply func()) bool {
	cs.inputMu.Lock()
	defer cs.inputMu.Unlock()
	line := cs.inputLines[cs.pingPane]
	cs.pingPane = ""
	if line == nil {
		return false
	}
	line.waiting = append(line.waiting, reply)
	return true
}

func (cs *connState) waitInputs() {
	cs.inputMu.Lock()
	if len(cs.inputLines) == 0 {
		cs.inputMu.Unlock()
		return
	}
	done := make(chan struct{})
	cs.inputsDone = done
	cs.inputMu.Unlock()
	<-done
}
