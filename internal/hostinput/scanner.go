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
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"
)

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
	escKey     = "\x1b[27u"
	maxPartial = 1 << 20
)

// Limits are the waits and the size a Scanner works to.
type Limits struct {
	// Esc is how long a lone ESC at the end of a read waits for the rest of a
	// sequence before it is the Escape key. Bubble Tea's own wait is the same.
	Esc time.Duration
	// Split is how long the first two bytes of a sequence wait for the rest.
	// Alt+[ is the same two bytes.
	Split time.Duration
	// Stall is how long an open paste waits for more bytes before it ends
	// without its end marker. The first bytes of a character or of a sequence
	// that no key starts with wait as long.
	Stall time.Duration
	// Late is how long after a stall a read of more than one key is still the
	// rest of that paste. The first key typed alone ends it sooner.
	Late time.Duration
	// Max is the most paste bytes held at once. A longer paste goes out in
	// parts of this size, each one a paste.
	Max int
}

// DefaultLimits are the limits a client uses.
var DefaultLimits = Limits{
	Esc:   50 * time.Millisecond,
	Split: 200 * time.Millisecond,
	Stall: 2 * time.Second,
	Late:  10 * time.Second,
	Max:   8 << 20,
}

// Scanner frames bracketed pastes in a stream of terminal input. It does no
// I/O and keeps no clock: the caller gives it each read and the time, and
// calls Expire when Deadline passes.
type Scanner struct {
	Limits

	pasteToken func(string) string
	held       []byte
	heldTill   time.Time
	inPaste    bool
	paste      []byte
	stallAt    time.Time
	lateTill   time.Time
	escFree    time.Time
}

// NewScanner returns a Scanner that works to l.
func NewScanner(l Limits) *Scanner { return &Scanner{Limits: l} }

// Feed takes one read from the terminal, read at now, and appends to out the
// bytes that may go on to the decoder. An end marker with no paste open ends
// the rest of a paste that stalled: the bytes before it in the same read go
// out as a paste, and the marker goes nowhere. Without the marker, a read that
// no person typed opens the stalled paste again.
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
	if now.Before(s.lateTill) && !s.inPaste && !bytes.Contains(buf, []byte(pasteStart)) {
		switch keys := loneKeys(buf); {
		case keys > 1:
			s.open(now)
		case keys == 1:
			s.lateTill = time.Time{}
		}
	}
	if !s.inPaste && len(buf) == 2 && buf[0] == 0x1b {
		c := buf[1]
		if c == '\t' || c == '\r' || c == 0x7f || c >= ' ' && c <= '~' && c != '\\' && sequence(buf) == 1 {
			out = append(out, "\x1b["...)
			if c >= 'A' && c <= 'Z' {
				out = strconv.AppendInt(out, int64(c+'a'-'A'), 10)
				out = append(out, ':')
				out = strconv.AppendInt(out, int64(c), 10)
				return append(out, ";4u"...)
			}
			out = strconv.AppendInt(out, int64(c), 10)
			return append(out, ";3u"...)
		}
	}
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
			out = s.frame(out, buf[:e], false)
			buf = buf[e+len(pasteEnd):]
			s.lateTill = time.Time{}
			continue
		}
		if i >= 0 {
			out = append(out, buf[:i]...)
			buf = buf[i+len(pasteStart):]
			s.open(now)
			continue
		}
		k := partial(buf)
		out = append(out, buf[:len(buf)-k]...)
		if k > 0 {
			s.held = append(s.held, buf[len(buf)-k:]...)
			s.heldTill = now.Add(s.wait(s.held))
		}
		return out
	}
	return out
}

func (s *Scanner) wait(held []byte) time.Duration {
	switch {
	case held[0] != 0x1b || len(held) > 2 && held[1] != 0x1b:
		return s.Stall
	case string(held) == "\x1b[":
		return s.Split
	}
	return s.Esc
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
		out = s.close(out)
		s.lateTill = now.Add(s.Late)
		return out
	}
	if !now.Before(s.lateTill) {
		s.lateTill = time.Time{}
	}
	if len(s.held) == 0 || now.Before(s.heldTill) {
		return out
	}
	if string(s.held) == "\x1b" {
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
	case !s.lateTill.IsZero():
		return s.lateTill, true
	}
	return time.Time{}, false
}

// Pasting reports whether a paste is open, or has stalled and its rest can
// still come.
func (s *Scanner) Pasting() bool { return s.inPaste || !s.lateTill.IsZero() }

// Rest is what the Scanner holds, as the terminal sent it. Another Scanner
// that is fed these bytes goes on where this one is.
func (s *Scanner) Rest() []byte {
	if !s.inPaste {
		return bytes.Clone(s.held)
	}
	return slices.Concat([]byte(pasteStart), s.paste, s.held)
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

func loneKeys(b []byte) int {
	n := 0
	for len(b) > 0 && n < 2 {
		if b[0] == 0x1b {
			_, _, size, _ := ansi.DecodeSequence(b, ansi.NormalState, nil)
			b = b[max(size, 1):]
			continue
		}
		_, size := utf8.DecodeRune(b)
		b = b[size:]
		n++
	}
	return n
}

func (s *Scanner) open(now time.Time) {
	s.lateTill = time.Time{}
	s.inPaste = true
	s.stallAt = now.Add(s.Stall)
}

func (s *Scanner) close(out []byte) []byte {
	out = s.frame(out, s.paste, true)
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
	out = s.frame(out, s.paste[:cut], true)
	s.paste = append(s.paste[:0], s.paste[cut:]...)
	return out
}

func (s *Scanner) frame(out, text []byte, empty bool) []byte {
	clean := vt.SanitizePaste(string(text))
	if clean == "" && (len(text) > 0 || !empty) {
		return out
	}
	if s.pasteToken != nil && len(clean) >= 4096 {
		clean = s.pasteToken(clean)
	}
	out = append(out, pasteStart...)
	out = append(out, clean...)
	return append(out, pasteEnd...)
}

func partial(buf []byte) int {
	for i := 0; ; {
		e := bytes.IndexByte(buf[i:], 0x1b)
		if e < 0 {
			return partialRune(buf)
		}
		i += e
		n := sequence(buf[i:])
		if n > 0 {
			i += n
			continue
		}
		tail := len(buf) - i
		if i > 0 && buf[i-1] == 0x1b {
			if tail == 1 {
				return 0
			}
			tail++
		}
		if tail > maxPartial {
			return 0
		}
		return tail
	}
}

func sequence(b []byte) int {
	if len(b) == 1 {
		return 0
	}
	switch b[1] {
	case '[':
		for i := 2; i < len(b); i++ {
			switch c := b[i]; {
			case c >= 0x40 && c <= 0x7e:
				return i + 1
			case c < 0x20 || c > 0x3f:
				return i
			}
		}
		return 0
	case 'O':
		if len(b) < 3 {
			return 0
		}
		return 3
	case ']', 'P', '_', '^', 'X':
		for i := 2; i < len(b); i++ {
			switch b[i] {
			case 0x07:
				return i + 1
			case 0x1b:
				if i+1 == len(b) {
					return 0
				}
				if b[i+1] == '\\' {
					return i + 2
				}
				return i
			}
		}
		return 0
	}
	return 1
}

func partialRune(buf []byte) int {
	for j := len(buf) - 1; j >= max(len(buf)-utf8.UTFMax+1, 0) && buf[j] >= 0x80; j-- {
		if utf8.RuneStart(buf[j]) {
			if utf8.FullRune(buf[j:]) {
				return 0
			}
			if j > 0 && buf[j-1] == 0x1b {
				j--
			}
			return len(buf) - j
		}
	}
	return 0
}

func tailPrefix(buf []byte, marker string) int {
	for k := min(len(buf), len(marker)-1); k > 0; k-- {
		if string(buf[len(buf)-k:]) == marker[:k] {
			return k
		}
	}
	return 0
}
