package main

import "time"

type inputFilter struct {
	state inputState
	intro byte
}

type inputState uint8

const (
	inGround inputState = iota
	inEsc
	inIntro
	inString
	inStringEsc
)

const inputHoldWait = 20 * time.Millisecond

func (f *inputFilter) Write(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch f.state {
		case inGround:
			if c == esc {
				f.state = inEsc
				continue
			}
			out = append(out, c)
		case inEsc:
			switch c {
			case ']', 'P', '_', 'X', '^':
				f.state = inIntro
				f.intro = c
			case esc:
				out = append(out, esc)
			default:
				out = append(out, esc, c)
				f.state = inGround
			}
		case inIntro:
			f.state = inString
			i--
		case inString:
			switch {
			case c == esc:
				f.state = inStringEsc
			case c == bel:
				f.state = inGround
			case c < 0x20 || c == 0x7f:
				f.state = inGround
				out = append(out, c)
			}
		case inStringEsc:
			f.state = inGround
			if c != '\\' {
				f.state = inEsc
				i--
			}
		}
	}
	return out
}

func (f *inputFilter) Holding() bool {
	return f.state == inEsc || f.state == inIntro
}

func (f *inputFilter) Flush() []byte {
	switch f.state {
	case inEsc:
		f.state = inGround
		return []byte{esc}
	case inIntro:
		f.state = inGround
		return []byte{esc, f.intro}
	}
	return nil
}

func forwardKeys(f *inputFilter, keys <-chan []byte, send func([]byte)) {
	var flush <-chan time.Time
	for {
		select {
		case b, ok := <-keys:
			if !ok {
				if out := f.Flush(); len(out) > 0 {
					send(out)
				}
				return
			}
			if out := f.Write(b); len(out) > 0 {
				send(out)
			}
			flush = nil
			if f.Holding() {
				flush = time.After(inputHoldWait)
			}
		case <-flush:
			flush = nil
			if out := f.Flush(); len(out) > 0 {
				send(out)
			}
		}
	}
}
