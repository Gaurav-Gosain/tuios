// Command gallery shows every tuios/ui component, with a theme and depth
// switcher. With -shot it draws every page at every theme and depth and
// writes PNG frames instead of running.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/ui"
	"tuios.dev/ui/agent"
	"tuios.dev/ui/examples/gallery/app"
)

func validatePage(name string) error {
	if name != "" && app.PageIndex(name) < 0 {
		return fmt.Errorf("no page has the name %q. Set -page to a name from this list.\n%s", name, strings.Join(app.PageNames(), ", "))
	}
	return nil
}

func main() {
	shotDir := flag.String("shot", "", "write every page at every theme and depth as PNG frames to this directory, then exit")
	only := flag.String("page", "", "start on the page with this name; with -shot, draw only that page")
	cols := flag.Int("w", 132, "with -shot, the frame width in cells")
	rows := flag.Int("h", 40, "with -shot, the frame height in cells")
	font := flag.String("font", "/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-Regular.ttf", "with -shot, the font file")
	sock := flag.String("agent", os.Getenv(agent.SocketEnv), "serve agents on this Unix socket")
	pictures := flag.String("pictures", "auto", "how to show pictures: auto, kitty, sixel, iterm2 or cells")
	flag.Parse()
	if err := validatePage(*only); err != nil {
		fmt.Fprintln(os.Stderr, "gallery:", err)
		os.Exit(2)
	}
	if *shotDir != "" {
		if err := shots(*shotDir, *only, *cols, *rows, *font); err != nil {
			fmt.Fprintln(os.Stderr, "gallery:", err)
			os.Exit(1)
		}
		return
	}
	m := app.New(80, 24)
	m.Open(*only)
	protocols := map[string]bt.ImageProtocol{"auto": bt.ImageProtocolAuto, "kitty": bt.ImageProtocolKitty,
		"sixel": bt.ImageProtocolSixel, "iterm2": bt.ImageProtocolITerm2, "cells": bt.ImageProtocolHalfBlocks}
	proto, ok := protocols[*pictures]
	if !ok {
		fmt.Fprintln(os.Stderr, "gallery: -pictures takes auto, kitty, sixel, iterm2 or cells")
		os.Exit(2)
	}
	p := bt.NewProgram(m, bt.WithImageProtocol(proto))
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
