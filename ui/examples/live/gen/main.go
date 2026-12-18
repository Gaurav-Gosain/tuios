// Command gen writes the static site of the live gallery into public/: the
// page, with the palettes of the gallery themes, and the curl tour. gen
// draws the tour at a few common sizes, in the dark and the light theme. It
// writes one file per size and theme: the pages as ANSI frames, with a NUL
// byte between pages. worker.mjs streams these files with a pause between
// pages, so a curl request only sends bytes.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tuios.dev/ui/examples/gallery/app"
)

var sizes = [][2]int{{80, 24}, {100, 30}, {120, 36}, {160, 45}}

func main() {
	out := flag.String("o", "public", "the directory to write to")
	ex := flag.String("examples", "", "the folders of the playground examples, split by commas")
	flag.Parse()
	if err := run(*out, *ex); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run(out, exDirs string) error {
	tour := filepath.Join(out, "tour")
	if err := os.MkdirAll(tour, 0o755); err != nil { //nolint:gosec // a public static site
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "index.html"), []byte(page()), 0o644); err != nil { //nolint:gosec // a public static site
		return err
	}
	examples, err := readExamples(exDirs)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "play.html"), []byte(playPage(examples)), 0o644); err != nil { //nolint:gosec // a public static site
		return err
	}
	for _, theme := range []string{"dark", "light"} {
		for _, s := range sizes {
			var b bytes.Buffer
			for i, p := range app.Tour(s[0], s[1], theme, app.TourFooter) {
				if i > 0 {
					b.WriteByte(0)
				}
				b.Write(p.ANSI)
			}
			name := filepath.Join(tour, fmt.Sprintf("%s-%dx%d.ans", theme, s[0], s[1]))
			if err := os.WriteFile(name, b.Bytes(), 0o644); err != nil { //nolint:gosec // a public static site
				return err
			}
		}
	}
	return nil
}

func readExamples(dirs string) ([]example, error) {
	var out []example
	for _, dir := range strings.Split(dirs, ",") {
		if dir == "" {
			continue
		}
		names, err := filepath.Glob(filepath.Join(dir, "*.tml"))
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			b, err := os.ReadFile(name)
			if err != nil {
				return nil, err
			}
			ex := example{Name: strings.TrimSuffix(filepath.Base(name), ".tml"), Src: string(b)}
			if ex.Name == "dashboard" {
				out = append([]example{ex}, out...)
			} else {
				out = append(out, ex)
			}
		}
	}
	return out, nil
}
