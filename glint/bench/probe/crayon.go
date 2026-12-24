//go:build crayon

package main

import "samouly.fun/crayon"

func scan(path string, lines []string) {
	l := crayon.Detect(path, lines[0])
	sc := crayon.NewScanner(l)
	var buf []crayon.Span
	for _, s := range lines {
		buf = sc.ScanLine(buf[:0], s)
	}
}
