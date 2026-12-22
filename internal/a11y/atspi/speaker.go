//go:build linux

package atspi

import (
	"strconv"
	"strings"
	"time"
)

const outputLines = 3

const outputGap = 700 * time.Millisecond

type speaker struct {
	last  time.Time
	lines []string
	n     int
}

func (s *speaker) add(now time.Time, lines []string, more int) (say string, wait time.Duration) {
	if len(lines)+more == 0 {
		return "", 0
	}
	if len(s.lines) <= outputLines {
		s.lines = append(s.lines, lines[:min(len(lines), outputLines+1-len(s.lines))]...)
	}
	s.n += len(lines) + more
	if d := now.Sub(s.last); d < outputGap {
		return "", outputGap - d
	}
	return s.flush(now), 0
}

func (s *speaker) flush(now time.Time) string {
	if s.n == 0 {
		return ""
	}
	say := strings.Join(s.lines, "\n")
	if s.n > outputLines {
		say = strconv.Itoa(s.n) + " new lines"
	}
	s.lines, s.n, s.last = s.lines[:0], 0, now
	return say
}
