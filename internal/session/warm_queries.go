package session

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
)

func stripTerminalQueries(out []byte) []byte {
	res := make([]byte, 0, len(out))
	for i := 0; i < len(out); {
		if out[i] != 0x1b || i+1 >= len(out) {
			res = append(res, out[i])
			i++
			continue
		}
		var end int
		var query bool
		switch out[i+1] {
		case '[':
			end, query = scanCSIQuery(out, i+2)
		case ']':
			end, query = scanStringQuery(out, i+2, oscQuery)
		case 'P':
			end, query = scanStringQuery(out, i+2, dcsQuery)
		case '_':
			end, query = scanStringQuery(out, i+2, apcQuery)
		default:
			res = append(res, out[i])
			i++
			continue
		}
		if end < 0 {
			return append(res, out[i:]...)
		}
		if !query {
			res = append(res, out[i:end]...)
		}
		i = end
	}
	return res
}

func scanCSIQuery(b []byte, i int) (end int, query bool) {
	start := i
	for i < len(b) && b[i] >= 0x30 && b[i] <= 0x3f {
		i++
	}
	params := string(b[start:i])
	imStart := i
	for i < len(b) && b[i] >= 0x20 && b[i] <= 0x2f {
		i++
	}
	inter := string(b[imStart:i])
	if i >= len(b) {
		return -1, false
	}
	final := b[i]
	if final < 0x40 || final > 0x7e {
		return i, false
	}
	prefix := byte(0)
	if params != "" && strings.ContainsRune("<=>?", rune(params[0])) {
		prefix, params = params[0], params[1:]
	}
	first := -1
	if p, _, _ := strings.Cut(params, ";"); p != "" {
		first, _ = strconv.Atoi(p)
	}
	switch {
	case final == 'c' && inter == "":
		query = true
	case final == 'n' && inter == "":
		query = true
	case final == 'u' && prefix == '?':
		query = true
	case final == 'q' && prefix == '>':
		query = true
	case final == 'p' && inter == "$":
		query = true
	case (final == 'S' || final == 'm') && prefix == '?':
		query = true
	case final == 't' && prefix == 0 && slices.Contains([]int{11, 13, 14, 15, 16, 18, 19, 20, 21}, first):
		query = true
	}
	return i + 1, query
}

func scanStringQuery(b []byte, i int, isQuery func([]byte) bool) (end int, query bool) {
	for j := i; j < len(b); j++ {
		switch {
		case b[j] == 0x07:
			return j + 1, isQuery(b[i:j])
		case b[j] == 0x1b && j+1 < len(b) && b[j+1] == '\\':
			return j + 2, isQuery(b[i:j])
		case b[j] == 0x1b && j+1 >= len(b):
			return -1, false
		}
	}
	return -1, false
}

func oscQuery(body []byte) bool {
	for _, f := range bytes.Split(body, []byte(";")) {
		if string(f) == "?" {
			return true
		}
	}
	return false
}

func dcsQuery(body []byte) bool {
	return bytes.HasPrefix(body, []byte("+q")) || bytes.HasPrefix(body, []byte("$q"))
}

func apcQuery(body []byte) bool {
	if len(body) == 0 || body[0] != 'G' {
		return false
	}
	ctrl, _, _ := bytes.Cut(body[1:], []byte(";"))
	for _, kv := range bytes.Split(ctrl, []byte(",")) {
		if string(kv) == "a=q" {
			return true
		}
	}
	return false
}
