package main

import (
	"log"
	"os"
	"time"
)

var lookTrace = os.Getenv("GUIOS_LOOK_TRACE") != ""

func (l *fileLook) mark(what string) {
	if !lookTrace {
		return
	}
	if l.marked == nil {
		l.marked = map[string]bool{}
	}
	if l.marked[what] {
		return
	}
	l.marked[what] = true
	log.Printf("look %s %s %.1f ms", l.name, what, float64(time.Since(l.since).Microseconds())/1000)
}
