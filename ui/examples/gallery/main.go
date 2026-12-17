// Command gallery shows every tuios/ui component, with a theme and depth
// switcher. With -shot it draws every page at every theme and depth and
// writes PNG frames instead of running.
package main

import (
	"flag"
	"fmt"
	"os"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/ui/examples/gallery/app"
)

func main() {
	shotDir := flag.String("shot", "", "write every page at every theme and depth as PNG frames to this directory, then exit")
	only := flag.String("page", "", "with -shot, draw only the page with this name")
	cols := flag.Int("w", 132, "with -shot, the frame width in cells")
	rows := flag.Int("h", 40, "with -shot, the frame height in cells")
	font := flag.String("font", "/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-Regular.ttf", "with -shot, the font file")
	flag.Parse()
	if *shotDir != "" {
		if err := shots(*shotDir, *only, *cols, *rows, *font); err != nil {
			fmt.Fprintln(os.Stderr, "gallery:", err)
			os.Exit(1)
		}
		return
	}
	if _, err := bt.NewProgram(app.New(80, 24)).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "gallery:", err)
		os.Exit(1)
	}
}
