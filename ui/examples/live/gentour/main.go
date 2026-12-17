// Command gentour draws the curl tour of the gallery at a few common sizes
// and writes it as ANSI files, one per page, for the live Worker to embed.
// Drawing a page on the Worker costs more CPU time than the free plan gives
// a request. build.sh runs it before marmot builds the Worker.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"tuios.dev/ui/examples/gallery/app"
)

var sizes = [][2]int{{80, 24}, {100, 30}, {120, 36}, {160, 45}}

func main() {
	out := flag.String("o", "tour", "the directory to write to")
	flag.Parse()
	for _, theme := range []string{"dark", "light"} {
		for _, s := range sizes {
			dir := filepath.Join(*out, fmt.Sprintf("%s-%dx%d", theme, s[0], s[1]))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fmt.Fprintln(os.Stderr, "gentour:", err)
				os.Exit(1)
			}
			for i, p := range app.Tour(s[0], s[1], theme) {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%02d.ans", i)), p.ANSI, 0o644); err != nil {
					fmt.Fprintln(os.Stderr, "gentour:", err)
					os.Exit(1)
				}
			}
		}
	}
}
