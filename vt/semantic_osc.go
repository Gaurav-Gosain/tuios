package vt

import (
	"bytes"
	"math"
)

type semanticOSC struct {
	mark      SemanticMarkerType
	freshLine bool
	exitCode  int
	key       string
}

const maxSemanticKey = 64

func parseBytesInt(b []byte) (int, bool) {
	if len(b) == 0 {
		return 0, false
	}
	neg := false
	i := 0
	if b[0] == '-' {
		neg = true
		i = 1
	} else if b[0] == '+' {
		i = 1
	}
	if i >= len(b) {
		return 0, false
	}
	var u uint64
	limit := uint64(math.MaxInt)
	if neg {
		limit = uint64(math.MaxInt) + 1
	}
	for ; i < len(b); i++ {
		c := b[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint64(c - '0')
		if u > (limit-d)/10 {
			return 0, false
		}
		u = u*10 + d
	}
	if neg {
		if u == uint64(math.MaxInt)+1 {
			return math.MinInt, true
		}
		return -int(u), true
	}
	return int(u), true
}

func parseSemanticOSC(payload []byte) (semanticOSC, bool) {
	_, rest, ok := bytes.Cut(payload, []byte(";"))
	code, opts, _ := bytes.Cut(rest, []byte(";"))
	if !ok || len(code) != 1 {
		return semanticOSC{}, false
	}
	cmd := semanticOSC{exitCode: -1}
	switch code[0] {
	case 'L':
		cmd.freshLine = true
	case 'A', 'N':
		cmd.mark, cmd.freshLine = MarkerPromptStart, true
	case 'P':
	case 'B', 'I':
		cmd.mark = MarkerCommandStart
	case 'C':
		cmd.mark = MarkerCommandExecuted
	case 'D':
		cmd.mark = MarkerCommandFinished
	default:
		return semanticOSC{}, false
	}
	first, haveKey := true, false
	for opt := range bytes.SplitSeq(opts, []byte(";")) {
		if !haveKey {
			if v, ok := bytes.CutPrefix(opt, []byte("tuios=")); ok && len(v) <= maxSemanticKey {
				cmd.key, haveKey = string(v), true
			}
		}
		if cmd.mark != MarkerCommandFinished {
			if haveKey {
				break
			}
			continue
		}
		if first && bytes.IndexByte(opt, '=') < 0 {
			if n, ok := parseBytesInt(opt); ok {
				cmd.exitCode = n
			}
		}
		first = false
		if v, ok := bytes.CutPrefix(opt, []byte("err=")); ok {
			switch n, ok := parseBytesInt(v); {
			case len(v) == 0:
				cmd.exitCode = 0
			case ok && n != 0:
				cmd.exitCode = n
			default:
				cmd.exitCode = 1
			}
		}
	}
	return cmd, true
}
