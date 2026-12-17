// Command gallery shows every tuios/ui component, with a theme and depth
// switcher. With -shot it draws every page at every theme and depth and
// writes PNG frames instead of running.
package main

import (
	"flag"
	"fmt"
	"os"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/ui"
	"tuios.dev/ui/agent"
	"tuios.dev/ui/examples/gallery/app"
)

func main() {
	shotDir := flag.String("shot", "", "write every page at every theme and depth as PNG frames to this directory, then exit")
	only := flag.String("page", "", "with -shot, draw only the page with this name")
	cols := flag.Int("w", 132, "with -shot, the frame width in cells")
	rows := flag.Int("h", 40, "with -shot, the frame height in cells")
	font := flag.String("font", "/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-Regular.ttf", "with -shot, the font file")
	sock := flag.String("agent", os.Getenv(agent.SocketEnv), "serve agents on this Unix socket")
	flag.Parse()
	if *shotDir != "" {
		if err := shots(*shotDir, *only, *cols, *rows, *font); err != nil {
			fmt.Fprintln(os.Stderr, "gallery:", err)
			os.Exit(1)
		}
		return
	}
	m := app.New(80, 24)
	p := bt.NewProgram(m)
	if *sock != "" {
		ln, err := agent.Listen(*sock)
		if err != nil {
			fmt.Fprintln(os.Stderr, "gallery:", err)
			os.Exit(1)
		}
		defer ln.Close()
		link := m.Agent(func(ev ui.Event) { p.Send(ev) })
		go func() { _ = link.Serve(ln) }()
	}
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "gallery:", err)
		os.Exit(1)
	}
}
