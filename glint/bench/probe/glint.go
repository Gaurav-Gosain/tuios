//go:build !crayon

package main

import "tuios.dev/glint"

func scan(path string, lines []string) {
	var st glint.State
	var buf []glint.Token
	l := glint.Detect(path, lines[0])
	for _, s := range lines {
		st, buf = l.Line(st, s, buf[:0])
	}
}
