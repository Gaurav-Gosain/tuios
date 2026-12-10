package client

import (
	"bytes"
	"regexp"
	"sync/atomic"
)

var (
	daemonAnsweredCSI = regexp.MustCompile(`^\x1b\[(?:[?>][0-9;]*c|[03]n|\?997;[0-9]+n|\??[0-9]+;[0-9]+\$y|\?[0-9]+u|[468];[0-9]+;[0-9]+t)$`)
	daemonAnsweredDCS = regexp.MustCompile(`^\x1bP(?:!\||>\||[01]\$r|[01]\+r)[^\x1b]*\x1b\\$`)
	daemonAnsweredOSC = regexp.MustCompile(`^\x1b\](?:1[0-9]|4;[0-9]+);rgb:[0-9a-fA-F/]+(?:\x07|\x1b\\)$`)
	cursorReport      = regexp.MustCompile(`^\x1b\[[0-9]+;[0-9]+R$`)
	cursorQuery       = []byte("\x1b[6n")
)

type replyGuard struct {
	cursorAsked atomic.Int32
}

func (g *replyGuard) output(p []byte) {
	if n := bytes.Count(p, cursorQuery); n > 0 {
		if g.cursorAsked.Add(int32(n)) > 64 {
			g.cursorAsked.Store(64)
		}
	}
}

func (g *replyGuard) daemonAnswered(p []byte) bool {
	if len(p) < 3 || p[0] != 0x1b {
		return false
	}
	switch p[1] {
	case '[':
		if daemonAnsweredCSI.Match(p) {
			return true
		}
		if cursorReport.Match(p) {
			for {
				n := g.cursorAsked.Load()
				if n <= 0 {
					return false
				}
				if g.cursorAsked.CompareAndSwap(n, n-1) {
					return true
				}
			}
		}
	case 'P':
		return daemonAnsweredDCS.Match(p)
	case ']':
		return daemonAnsweredOSC.Match(p)
	}
	return false
}
