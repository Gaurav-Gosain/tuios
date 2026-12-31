package main

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi/parser"
)

type queryFilter struct {
	dropStatus bool
	state      parser.State
	mode       filterMode
	seq        []byte
	scratch    []byte
	strEsc     bool
	u          utf8Run
}

type filterMode uint8

const (
	modeHold filterMode = iota
	modePass
	modeDrop
)

const stringHeadMax = 256

const oscHoldMax = 64 << 10

const oscNumberMax = 16

const csiMax = 128

const (
	esc = 0x1b
	can = 0x18
	sub = 0x1a
	bel = 0x07
	enq = 0x05
)

var (
	statusHead = []byte("\x1b]7501;")
	stTerm     = []byte{esc, '\\'}
	belTerm    = []byte{bel}
	replaced   = []byte("\uFFFD")
)

func (f *queryFilter) Write(b []byte) []byte {
	out := make([]byte, 0, len(b)+16)
	for len(b) > 0 {
		n := f.plainRun(b)
		if n == 0 {
			out = f.step(out, b[0])
			b = b[1:]
			continue
		}
		if f.state == parser.GroundState || f.mode == modePass {
			out = append(out, b[:n]...)
		}
		b = b[n:]
	}
	return out
}

func (f *queryFilter) plainRun(b []byte) int {
	if f.u.need != 0 {
		return 0
	}
	inString := false
	if f.state != parser.GroundState {
		if f.strEsc || f.mode == modeHold || !isStringState(f.state) {
			return 0
		}
		inString = true
	}
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c >= 0x20 && c < 0x7f:
			i++
		case c == esc && !inString:
			n := plainCSI(b[i:])
			if n == 0 {
				return i
			}
			i += n
		case c < 0x20:
			if inString || c == esc || c == enq || c == can || c == sub {
				return i
			}
			i++
		case c == 0x7f:
			return i
		default:
			r, size := utf8.DecodeRune(b[i:])
			if size < 2 || r <= 0x9f {
				return i
			}
			i += size
		}
	}
	return len(b)
}

func plainCSI(b []byte) int {
	if len(b) < 3 || b[1] != '[' {
		return 0
	}
	for i := 2; i < min(len(b), csiMax); i++ {
		c := b[i]
		if c >= '0' && c <= ';' {
			continue
		}
		if c == 'm' || c == 'H' || c == 'J' || c == 'K' || c >= 'A' && c <= 'G' {
			return i + 1
		}
		return 0
	}
	return 0
}

func (f *queryFilter) atGround() bool {
	return f.state == parser.GroundState && f.u.need == 0
}

func (f *queryFilter) reset() {
	f.state = parser.GroundState
	f.mode = modeHold
	f.seq = f.seq[:0]
	f.strEsc = false
}

func isStringState(st parser.State) bool {
	switch st {
	case parser.OscStringState, parser.DcsStringState, parser.ApcStringState,
		parser.SosStringState, parser.PmStringState:
		return true
	}
	return false
}

func (f *queryFilter) step(out []byte, c byte) []byte {
	if isStringState(f.state) {
		return f.stringByte(out, c)
	}
	if c >= utf8.RuneSelf {
		if f.state != parser.GroundState {
			f.reset()
		}
		return f.u.feed(out, c)
	}
	out = f.u.flush(out)
	next, action := parser.Table.Transition(f.state, c)
	switch action {
	case parser.PrintAction:
		return append(out, c)
	case parser.ExecuteAction:
		if next == parser.GroundState && f.state != parser.GroundState {
			f.reset()
		}
		if c != enq {
			out = append(out, c)
		}
		return out
	case parser.ClearAction:
		if c == esc {
			f.reset()
			f.state = parser.EscapeState
			f.seq = append(f.seq, esc)
			return out
		}
		f.state = next
		f.hold(c)
		return out
	case parser.CollectAction, parser.ParamAction, parser.PrefixAction:
		f.state = next
		f.hold(c)
		return out
	case parser.DispatchAction:
		f.seq = append(f.seq, c)
		if f.mode != modeDrop && !isRequest(f.seq) {
			out = append(out, f.seq...)
		}
		f.reset()
		return out
	case parser.StartAction:
		f.state = next
		f.seq = append(f.seq, c)
		switch {
		case f.mode == modeDrop || next == parser.SosStringState || next == parser.PmStringState:
			f.mode = modeDrop
			f.seq = f.seq[:0]
		case next == parser.DcsStringState:
			if isDCSRequest(f.seq) {
				f.mode = modeDrop
			} else {
				out = append(out, f.seq...)
				f.mode = modePass
			}
			f.seq = f.seq[:0]
		}
		return out
	case parser.PutAction:
		f.state = next
		f.mode = modeDrop
		f.seq = f.seq[:0]
		return out
	}
	privateLate := (f.state == parser.CsiParamState || f.state == parser.DcsParamState) && c >= 0x3c && c <= 0x3f
	if privateLate || (next == parser.GroundState && f.state != parser.GroundState) {
		f.mode = modeDrop
		f.seq = f.seq[:0]
	}
	return out
}

func (f *queryFilter) hold(c byte) {
	if f.mode == modeDrop {
		return
	}
	f.seq = append(f.seq, c)
	if len(f.seq) > csiMax {
		f.seq = f.seq[:0]
		f.mode = modeDrop
	}
}

func (f *queryFilter) stringByte(out []byte, c byte) []byte {
	if f.strEsc {
		f.strEsc = false
		out = f.endString(out, stTerm)
		if c == '\\' {
			return out
		}
		f.state = parser.EscapeState
		f.seq = append(f.seq, esc)
		return f.step(out, c)
	}
	switch {
	case c == esc:
		f.strEsc = true
		return out
	case c == can || c == sub:
		if f.mode == modePass {
			out = append(out, c)
		}
		f.u = utf8Run{}
		f.reset()
		return out
	case c == bel && f.state == parser.OscStringState:
		return f.endString(out, belTerm)
	case c >= utf8.RuneSelf:
		f.scratch = f.u.feed(f.scratch[:0], c)
	case c < 0x20 || c == 0x7f:
		return out
	default:
		f.scratch = append(f.u.flush(f.scratch[:0]), c)
	}
	for _, d := range f.scratch {
		out = f.put(out, d)
	}
	return out
}

func (f *queryFilter) put(out []byte, d byte) []byte {
	switch f.mode {
	case modePass:
		return append(out, d)
	case modeDrop:
		return out
	}
	f.seq = append(f.seq, d)
	if f.dropStatus && bytes.Equal(f.seq, statusHead) {
		f.mode = modeDrop
		f.seq = f.seq[:0]
		return out
	}
	var decided, keep bool
	emit := f.seq
	if f.state == parser.OscStringState {
		decided, keep = decideOSC(f.seq[2:])
	} else {
		decided, keep, emit = decideAPC(f.seq)
	}
	switch {
	case decided && keep:
		out = append(out, emit...)
		f.mode = modePass
		f.seq = f.seq[:0]
	case decided:
		f.mode = modeDrop
		f.seq = f.seq[:0]
	case len(f.seq) > oscHoldMax, f.state != parser.OscStringState && len(f.seq) > stringHeadMax:
		f.mode = modeDrop
		f.seq = f.seq[:0]
	}
	return out
}

func (f *queryFilter) endString(out, term []byte) []byte {
	f.scratch = f.u.flush(f.scratch[:0])
	for _, d := range f.scratch {
		out = f.put(out, d)
	}
	switch f.mode {
	case modePass:
		out = append(out, term...)
	case modeHold:
		if keep, seq := f.decideEnd(); keep {
			out = append(out, seq...)
			out = append(out, term...)
		}
	}
	f.reset()
	return out
}

func (f *queryFilter) decideEnd() (bool, []byte) {
	body := f.seq[2:]
	if f.state == parser.OscStringState {
		if decided, keep := decideOSC(body); decided {
			return keep, f.seq
		}
		return !isOSCQuery(string(body)), f.seq
	}
	if bytes.HasPrefix(body, []byte("tsp")) {
		return false, nil
	}
	if len(body) > 0 && body[0] == 'G' {
		return kittyCommand(body[1:], nil)
	}
	return true, f.seq
}

func isRequest(seq []byte) bool {
	if seq[1] == '[' {
		return isCSIRequest(seq)
	}
	if len(seq) == 3 && seq[1] == ' ' {
		return strings.IndexByte("GLMN", seq[2]) >= 0
	}
	if len(seq) == 3 && seq[1] == '%' {
		return true
	}
	return len(seq) == 2 && seq[1] == 'Z'
}

func isDCSRequest(seq []byte) bool {
	final := seq[len(seq)-1]
	var inter []byte
	for _, c := range seq[2 : len(seq)-1] {
		if c >= 0x20 && c <= 0x2f {
			inter = append(inter, c)
		}
	}
	switch string(inter) {
	case "$":
		return final == 'q'
	case "+":
		return final == 'q' || final == 'Q'
	}
	return false
}

func isCSIRequest(seq []byte) bool {
	body := seq[2 : len(seq)-1]
	final := seq[len(seq)-1]
	prefix := byte(0)
	if len(body) > 0 && body[0] >= 0x3c && body[0] <= 0x3f {
		prefix = body[0]
		body = body[1:]
	}
	params, inter := body, ""
	if j := bytes.IndexFunc(body, func(r rune) bool { return r >= 0x20 && r <= 0x2f }); j >= 0 {
		params, inter = body[:j], string(body[j:])
	}
	first, _, _ := strings.Cut(string(params), ";")
	first, _, _ = strings.Cut(first, ":")
	first = trimZeros(first)
	switch inter {
	case "":
		switch final {
		case 'c':
			return true
		case 'n':
			return prefix == 0 || prefix == '?'
		case 'q':
			return prefix == '>'
		case 'u', 'S', 'm':
			return prefix == '?'
		case 'x':
			return prefix == 0
		case 't':
			switch first {
			case "11", "13", "14", "15", "16", "18", "19", "20", "21":
				return prefix == 0
			}
		}
	case "$":
		return final == 'p' || final == 'w' || final == 'u'
	case "*":
		return final == 'y'
	case "\"":
		return final == 'v' || final == 'p'
	case "&":
		return final == 'u'
	case "#":
		return final == 'R'
	}
	return false
}

func decideOSC(body []byte) (decided, keep bool) {
	semi := bytes.IndexByte(body, ';')
	num := body
	if semi >= 0 {
		num = body[:semi]
	}
	for _, c := range num {
		if c < '0' || c > '9' {
			return true, false
		}
	}
	if len(num) > oscNumberMax {
		return true, false
	}
	if semi < 0 {
		return false, false
	}
	switch trimZeros(string(num)) {
	case "4", "5", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "21", "22", "50":
		return false, false
	case "52":
		_, data, ok := bytes.Cut(body[semi+1:], []byte(";"))
		if !ok || len(data) == 0 {
			return false, false
		}
		return true, data[0] != '?'
	}
	return true, true
}

func decideAPC(seq []byte) (decided, keep bool, out []byte) {
	body := seq[2:]
	if len(body) < 3 && bytes.HasPrefix([]byte("tsp"), body) {
		return false, false, nil
	}
	if bytes.HasPrefix(body, []byte("tsp")) {
		return true, false, nil
	}
	if body[0] != 'G' {
		return true, true, seq
	}
	semi := bytes.IndexByte(body, ';')
	if semi < 0 {
		return false, false, nil
	}
	keep, out = kittyCommand(body[1:semi], body[semi:])
	return true, keep, out
}

func trimZeros(s string) string {
	t := strings.TrimLeft(s, "0")
	if t == "" && s != "" {
		return "0"
	}
	return t
}

func kittyCommand(keys, rest []byte) (bool, []byte) {
	kept := make([]string, 0, 8)
	for kv := range strings.SplitSeq(string(keys), ",") {
		if kv == "a=q" {
			return false, nil
		}
		if strings.HasPrefix(kv, "q=") || kv == "" {
			continue
		}
		kept = append(kept, kv)
	}
	out := make([]byte, 0, len(keys)+len(rest)+8)
	out = append(out, esc, '_', 'G')
	out = append(out, "q=2"...)
	for _, kv := range kept {
		out = append(out, ',')
		out = append(out, kv...)
	}
	return true, append(out, rest...)
}

func isOSCQuery(body string) bool {
	cmd, args, _ := strings.Cut(body, ";")
	switch trimZeros(cmd) {
	case "4", "5":
		parts := strings.Split(args, ";")
		for i := 1; i < len(parts); i += 2 {
			if strings.HasPrefix(parts[i], "?") {
				return true
			}
		}
	case "10", "11", "12", "13", "14", "15", "16", "17", "18", "19", "22", "50":
		for p := range strings.SplitSeq(args, ";") {
			if strings.HasPrefix(p, "?") {
				return true
			}
		}
	case "21":
		for kv := range strings.SplitSeq(args, ";") {
			_, v, _ := strings.Cut(kv, "=")
			if strings.HasPrefix(kv, "?") || strings.HasPrefix(v, "?") {
				return true
			}
		}
	case "52":
		_, data, _ := strings.Cut(args, ";")
		return data == "" || strings.HasPrefix(data, "?")
	}
	return false
}

type utf8Run struct {
	buf  [utf8.UTFMax]byte
	n    int
	need int
}

func (u *utf8Run) feed(dst []byte, c byte) []byte {
	if u.need > 0 {
		if c&0xc0 == 0x80 {
			u.buf[u.n] = c
			u.n++
			if u.n < u.need {
				return dst
			}
			n := u.n
			u.n, u.need = 0, 0
			r, size := utf8.DecodeRune(u.buf[:n])
			switch {
			case r == utf8.RuneError && size <= 1:
				return append(dst, replaced...)
			case r >= 0x80 && r <= 0x9f:
				return dst
			}
			return append(dst, u.buf[:n]...)
		}
		dst = u.flush(dst)
	}
	var w int
	switch {
	case c >= 0xc2 && c <= 0xdf:
		w = 2
	case c >= 0xe0 && c <= 0xef:
		w = 3
	case c >= 0xf0 && c <= 0xf4:
		w = 4
	default:
		return append(dst, replaced...)
	}
	u.buf[0] = c
	u.n, u.need = 1, w
	return dst
}

func (u *utf8Run) flush(dst []byte) []byte {
	if u.need == 0 {
		return dst
	}
	u.n, u.need = 0, 0
	return append(dst, replaced...)
}
