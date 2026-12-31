package session

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

const secretPattern = `(?i)\b((?:[a-z0-9_]*(?:token|secret|password|passwd|api[_-]?key|access[_-]?key|private[_-]?key|credential)s?)\s*[=:]\s*|bearer\s+)("[^"]*"|'[^']*'|[^\s"']+)`

var (
	secretAnywhere = lazyre.New(secretPattern)
	secretHere     = lazyre.New(`^(?:` + secretPattern + `)`)
)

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
		start := -1
		switch s[i] {
		case '=', ':':
			start = secretNameStart(s[:i])
		case 'b', 'B':
			if hasFoldAt(s, i, secretBearer) && (i == 0 || !nameByte(s[i-1])) {
				start = i
			}
		}
		if start < done {
			continue
		}
		loc := secretHere().FindStringSubmatchIndex(s[start:])
		if loc == nil {
			continue
		}
		b.WriteString(s[done : start+loc[3]])
		b.WriteString("[redacted]")
		done = start + loc[1]
		i = done - 1
	}
	if done == 0 {
		return s
	}
	b.WriteString(s[done:])
	return b.String()
}

func secretNameStart(s string) int {
	name := strings.TrimRight(s, " \t\n\f\r")
	if n := len(name); n > 0 && name[n-1]|0x20 == 's' {
		name = name[:n-1]
	}
	for _, w := range secretNames {
		if at := len(name) - len(w); hasFoldAt(name, at, w) {
			return at
		}
	}
	key := len(name) - len("key")
	if !hasFoldAt(name, key, "key") {
		return -1
	}
	if key > 0 && (name[key-1] == '_' || name[key-1] == '-') {
		key--
	}
	for _, w := range secretKeyKinds {
		if at := key - len(w); hasFoldAt(name, at, w) {
			return at
		}
	}
	return -1
}

func hasFoldAt(s string, at int, word string) bool {
	return at >= 0 && at+len(word) <= len(s) && strings.EqualFold(s[at:at+len(word)], word)
}

func nameByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c|0x20 >= 'a' && c|0x20 <= 'z')
}
