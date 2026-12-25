package session

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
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

	start, last time.Time
	moved, cut  bool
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

func (r *verbLineReader) moveToSlow() bool {
	if !r.d.slowLine.sem.TryAcquire(r.d.slowLine.size) {
		return false
	}
	r.done()
	r.release = func() { r.d.slowLine.sem.Release(r.d.slowLine.size) }
	r.moved = true
	return true
}

func (r *verbLineReader) awaitBytes(got int) error {
	for {
		shared := r.start.Add(largeLineDeadline)
		if !r.moved && !time.Now().Before(shared) && !r.moveToSlow() {
			r.cut = true
			return errVerbLineBusy
		}
		by := r.last.Add(largeLineDeadline)
		if end := r.start.Add(largeLineTime(got)); end.Before(by) {
			by = end
		}
		early := !r.moved && shared.Before(by)
		if early {
			by = shared
		}
		_ = r.cs.conn.SetReadDeadline(by)
		_, err := r.br.Peek(1)
		if err == nil {
			r.last = time.Now()
			return nil
		}
		if !early || !errors.Is(err, os.ErrDeadlineExceeded) {
			return err
		}
	}
}

func (r *verbLineReader) fragment(large bool, got int) ([]byte, error) {
	if !large {
		return r.br.ReadSlice('\n')
	}
	if err := r.awaitBytes(got); err != nil {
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

func (r *verbLineReader) skipRest() {
	if !r.cut {
		return
	}
	r.done()
	_ = r.cs.conn.SetReadDeadline(time.Now().Add(largeLineDeadline))
	for n := 0; n < maxVerbLine; {
		frag, err := r.br.ReadSlice('\n')
		n += len(frag)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return
		}
	}
}

func (r *verbLineReader) next() ([]byte, error) {
	r.done()
	r.moved, r.cut = false, false
	var line []byte
	large := false
	for {
		frag, err := r.fragment(large, len(line))
		if len(line)+len(frag) > maxVerbLine {
			r.cut = err != nil
			return nil, errVerbLineTooLong
		}
		if !large && len(line)+len(frag) > largeVerbLine {
			large = true
			release, ok := r.d.readBudgetFor(r.cs).acquire(maxVerbLine*lineCopies, lineBudgetWait)
			if !ok {
				r.cut = err != nil
				return nil, errVerbLineBusy
			}
			r.release = release
			r.start = time.Now()
			r.last = r.start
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
