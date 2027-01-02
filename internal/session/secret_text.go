package session

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

const secretPattern = `(?i)\b((?:[a-z0-9_]*(?:token|secret|password|passwd|api[_-]?key|access[_-]?key|private[_-]?key|credential)s?)\s*[=:]\s*|bearer\s+)("[^"]*"|'[^']*'|[^\s"']+)`

var secretAnywhere = lazyre.New(secretPattern)

var (
	secretNames    = []string{"token", "secret", "password", "passwd", "credential"}
	secretKeyKinds = []string{"api", "access", "private"}
)

const (
	secretBearer = "bearer"
	longS        = "\xc5\xbf"
	kelvinSign   = "\xe2\x84\xaa"
)

func hideSecrets(s string) string {
	if strings.Contains(s, longS) || strings.Contains(s, kelvinSign) {
		return secretAnywhere().ReplaceAllString(s, "${1}[redacted]")
	}
	var b strings.Builder
	done := 0
	for i := 0; i < len(s); i++ {
		valStart := -1
		switch s[i] {
		case '=', ':':
			if secretNameStart(s[:i], done) >= done {
				j := i + 1
				for j < len(s) && isSecretSpace(s[j]) {
					j++
				}
				valStart = j
			}
		case 'b', 'B':
			if hasFoldAt(s, i, secretBearer) && (i == 0 || !nameByte(s[i-1])) {
				j := i + len(secretBearer)
				if j < len(s) && isSecretSpace(s[j]) {
					for j < len(s) && isSecretSpace(s[j]) {
						j++
					}
					valStart = j
				}
			}
		}
		if valStart < 0 {
			continue
		}
		valEnd := secretValueEnd(s, valStart)
		if valEnd < 0 {
			continue
		}
		if done == 0 {
			b.Grow(valStart + len("[redacted]") + len(s) - valEnd)
		}
		b.WriteString(s[done:valStart])
		b.WriteString("[redacted]")
		done = valEnd
		i = done - 1
	}
	if done == 0 {
		return s
	}
	b.WriteString(s[done:])
	if b.Cap() > 2*b.Len() && b.Cap()-b.Len() > 4096 {
		return strings.Clone(b.String())
	}
	return b.String()
}

func isSecretSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func secretValueEnd(s string, p int) int {
	if p >= len(s) {
		return -1
	}
	if q := s[p]; q == '"' || q == '\'' {
		if end := strings.IndexByte(s[p+1:], q); end >= 0 {
			return p + 1 + end + 1
		}
		return -1
	}
	end := p
	for end < len(s) {
		c := s[end]
		if c == '"' || c == '\'' || isSecretSpace(c) {
			break
		}
		end++
	}
	if end == p {
		return -1
	}
	return end
}

func secretNameStart(s string, minStart int) int {
	n := len(s)
	for n > minStart && isSecretSpace(s[n-1]) {
		n--
	}
	if n <= minStart {
		return -1
	}
	if s[n-1]|0x20 == 's' {
		n--
		if n <= minStart {
			return -1
		}
	}
	name := s[:n]
	switch name[n-1] | 0x20 {
	case 'n', 't', 'd', 'l':
		for _, w := range secretNames {
			if at := n - len(w); at >= minStart && hasFoldAt(name, at, w) {
				return at
			}
		}
		return -1
	case 'y':
		key := n - len("key")
		if key < minStart || !hasFoldAt(name, key, "key") {
			return -1
		}
		if key > minStart && (name[key-1] == '_' || name[key-1] == '-') {
			key--
		}
		for _, w := range secretKeyKinds {
			if at := key - len(w); at >= minStart && hasFoldAt(name, at, w) {
				return at
			}
		}
	}
	return -1
}

func hasFoldAt(s string, at int, word string) bool {
	if at < 0 || at+len(word) > len(s) {
		return false
	}
	for i := range len(word) {
		if s[at+i]|0x20 != word[i] {
			return false
		}
	}
	return true
}

func nameByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c|0x20 >= 'a' && c|0x20 <= 'z')
}
