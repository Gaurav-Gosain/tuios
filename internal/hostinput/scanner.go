// Package hostinput sits between the terminal a client runs in and Bubble
// Tea's input reader. It passes keys and terminal replies through as they
// come, and gives every bracketed paste to Bubble Tea whole, in one frame,
// with its control characters and invalid bytes already removed.
//
// Bubble Tea's reader decides on a 50 ms timer whether an escape sequence is
// complete, and decodes the bytes inside a paste as keys. A paste whose start
// marker is split across reads then arrives as typed keys, a character split
// across reads inside a paste is lost, a C1 byte in a paste starts a string
// that swallows the keys after it, and a paste whose end marker never comes
// holds all input. The Scanner here frames pastes on the raw bytes instead,
// so none of that reaches the decoder.
package hostinput

import (
	"bytes"
	"time"
	"unicode/utf8"

	"tuios.dev/vt"
)

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
	escKey     = "\x1b[27u"
)

// Limits are the waits and the size a Scanner works to.
type Limits struct {
	// Esc is how long a lone ESC at the end of a read waits for the rest of a
	// sequence before it is the Escape key. Bubble Tea's own wait is the same.
	Esc time.Duration
	// Split is how long the first bytes of a paste start marker wait for the
	// rest of the marker.
	Split time.Duration
	// Stall is how long an open paste waits for more bytes before it ends
	// without its end marker.
	Stall time.Duration
	// Max is the most paste bytes held at once. A longer paste goes out in
	// parts of this size, each one a paste.
	Max int
}

// DefaultLimits are the limits a client uses.
var DefaultLimits = Limits{
	Esc:   50 * time.Millisecond,
	Split: 200 * time.Millisecond,
	Stall: 2 * time.Second,
	Max:   8 << 20,
}

// Scanner frames bracketed pastes in a stream of terminal input. It does no
// I/O and keeps no clock: the caller gives it each read and the time, and
// calls Expire when Deadline passes.
type Scanner struct {
	Limits

	held     []byte
	heldTill time.Time
	inPaste  bool
	paste    []byte
	stallAt  time.Time
	escFree  time.Time
}

// NewScanner returns a Scanner that works to l.
func NewScanner(l Limits) *Scanner { return &Scanner{Limits: l} }

// Feed takes one read from the terminal, read at now, and appends to out the
// bytes that may go on to the decoder. An end marker with no paste open ends
// the rest of a paste that stalled: the bytes before it in the same read go
// out as a paste, and the marker goes nowhere.
func (s *Scanner) Feed(now time.Time, data, out []byte) []byte {
	buf := data
	if len(s.held) > 0 {
		buf = append(append(make([]byte, 0, len(s.held)+len(data)), s.held...), data...)
		s.held = nil
	}
	if !s.inPaste && now.Before(s.escFree) && bytes.HasPrefix(buf, []byte(pasteStart[1:])) {
		buf = buf[len(pasteStart)-1:]
		s.open(now)
	}
	s.escFree = time.Time{}
	for len(buf) > 0 {
		if s.inPaste {
			if i := bytes.Index(buf, []byte(pasteEnd)); i >= 0 {
				s.paste = append(s.paste, buf[:i]...)
				out = s.close(out)
				buf = buf[i+len(pasteEnd):]
				continue
			}
			k := tailPrefix(buf, pasteEnd)
			s.paste = append(s.paste, buf[:len(buf)-k]...)
			s.held = append(s.held, buf[len(buf)-k:]...)
			s.stallAt = now.Add(s.Stall)
			if len(s.paste) >= s.Max {
				out = s.part(out)
			}
			return out
		}
		i := bytes.Index(buf, []byte(pasteStart))
		if e := bytes.Index(buf, []byte(pasteEnd)); e >= 0 && (i < 0 || e < i) {
			out = frame(out, buf[:e], false)
			buf = buf[e+len(pasteEnd):]
			continue
		}
		if i >= 0 {
			out = append(out, buf[:i]...)
			buf = buf[i+len(pasteStart):]
			s.open(now)
			continue
		}
		k := tailPrefix(buf, pasteStart)
		if k == 1 && len(buf) >= 2 && buf[len(buf)-2] == 0x1b {
			k = 0
		}
		out = append(out, buf[:len(buf)-k]...)
		if k > 0 {
			s.held = append(s.held, buf[len(buf)-k:]...)
			wait := s.Split
			if k == 1 {
				wait = s.Esc
			}
			s.heldTill = now.Add(wait)
		}
		return out
	}
	return out
}

// Expire appends to out what the waits that ended by now let go: a held
// lone ESC as the Escape key, held marker bytes as they came, and a stalled
// paste as a paste.
func (s *Scanner) Expire(now time.Time, out []byte) []byte {
	if s.inPaste {
		if now.Before(s.stallAt) {
			return out
		}
		s.paste = append(s.paste, s.held...)
		s.held = nil
		return s.close(out)
	}
	if len(s.held) == 0 || now.Before(s.heldTill) {
		return out
	}
	if len(s.held) == 1 {
		out = append(out, escKey...)
		s.escFree = now.Add(s.Split)
	} else {
		out = append(out, s.held...)
	}
	s.held = nil
	return out
}

// Deadline is when Expire next has work, if it has any.
func (s *Scanner) Deadline() (time.Time, bool) {
	switch {
	case s.inPaste:
		return s.stallAt, true
	case len(s.held) > 0:
		return s.heldTill, true
	}
	return time.Time{}, false
}

// Flush appends to out everything the Scanner holds, for the end of input.
func (s *Scanner) Flush(out []byte) []byte {
	if s.inPaste {
		s.paste = append(s.paste, s.held...)
		s.held = nil
		return s.close(out)
	}
	out = append(out, s.held...)
	s.held = nil
	return out
}

func (s *Scanner) open(now time.Time) {
	s.inPaste = true
	s.stallAt = now.Add(s.Stall)
}

func (s *Scanner) close(out []byte) []byte {
	out = frame(out, s.paste, true)
	s.inPaste = false
	s.held = nil
	if cap(s.paste) > 64<<10 {
		s.paste = nil
	} else {
		s.paste = s.paste[:0]
	}
	return out
}

func (s *Scanner) part(out []byte) []byte {
	cut := len(s.paste)
	for j := cut - 1; j >= 0 && j >= len(s.paste)-utf8.UTFMax; j-- {
		if utf8.RuneStart(s.paste[j]) {
			if !utf8.FullRune(s.paste[j:]) {
				cut = j
			}
			break
		}
	}
	out = frame(out, s.paste[:cut], true)
	s.paste = append(s.paste[:0], s.paste[cut:]...)
	return out
}

func frame(out, text []byte, empty bool) []byte {
	clean := vt.SanitizePaste(string(text))
	if clean == "" && (len(text) > 0 || !empty) {
		return out
	}
	out = append(out, pasteStart...)
	out = append(out, clean...)
	return append(out, pasteEnd...)
}

func tailPrefix(buf []byte, marker string) int {
	for k := min(len(buf), len(marker)-1); k > 0; k-- {
		if string(buf[len(buf)-k:]) == marker[:k] {
			return k
		}
	}
	return 0
}
