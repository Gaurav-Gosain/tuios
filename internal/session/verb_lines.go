package session

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"time"
)

const (
	maxVerbLine       = 12 << 20
	largeVerbLine     = 64 << 10
	lineBudgetWait    = readBudgetWait
	largeLineDeadline = 30 * time.Second
	largeLineMinRate  = 32 << 10
	lineCopies        = 3
)

var (
	errVerbLineTooLong = errors.New("the request line is longer than the daemon takes")
	errVerbLineBusy    = errors.New("the daemon is busy with other large requests")
)

type verbLineReader struct {
	d       *Daemon
	cs      *connState
	br      *bufio.Reader
	release func()
}

func (r *verbLineReader) done() {
	if r.release != nil {
		r.release()
		r.release = nil
	}
}

func largeLineTime(n int) time.Duration {
	return largeLineDeadline + time.Duration(n)*time.Second/largeLineMinRate
}

func (r *verbLineReader) fragment(large bool, start time.Time, got int) ([]byte, error) {
	if !large {
		return r.br.ReadSlice('\n')
	}
	by := time.Now().Add(largeLineDeadline)
	if end := start.Add(largeLineTime(got)); end.Before(by) {
		by = end
	}
	_ = r.cs.conn.SetReadDeadline(by)
	if _, err := r.br.Peek(1); err != nil {
		return nil, err
	}
	frag, _ := r.br.Peek(r.br.Buffered())
	err := bufio.ErrBufferFull
	if i := bytes.IndexByte(frag, '\n'); i >= 0 {
		frag, err = frag[:i+1], nil
	}
	_, _ = r.br.Discard(len(frag))
	return frag, err
}

func (r *verbLineReader) next() ([]byte, error) {
	r.done()
	var line []byte
	large := false
	var start time.Time
	for {
		frag, err := r.fragment(large, start, len(line))
		if len(line)+len(frag) > maxVerbLine {
			return nil, errVerbLineTooLong
		}
		if !large && len(line)+len(frag) > largeVerbLine {
			large = true
			release, ok := r.d.readBudgetFor(r.cs).acquire(maxVerbLine*lineCopies, lineBudgetWait)
			if !ok {
				return nil, errVerbLineBusy
			}
			r.release = release
			start = time.Now()
		}
		line = append(line, frag...)
		switch {
		case err == nil:
			if large {
				_ = r.cs.conn.SetReadDeadline(time.Time{})
			}
			return line[:len(line)-1], nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(line) > 0:
			return line, nil
		default:
			r.done()
			return nil, err
		}
	}
}
