// Termdemo shows one daemon pane in a bare guios2 window, for working on
// the terminal pane before the app shell has slots.
//
//	go run ./cmd/guios2/term/termdemo -pane ID
package main

import (
	"flag"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"

	"github.com/Gaurav-Gosain/mygo/v2"
	_ "github.com/Gaurav-Gosain/mygo/v2/plugins/automation"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
)

func main() {
	id := flag.String("pane", "", "the pane to show")
	narrowAfter := flag.Duration("narrow", 0, "narrow the pane after this long")
	flag.Parse()
	if addr := os.Getenv("TERMDEMO_PPROF"); addr != "" {
		go func() { _ = http.ListenAndServe(addr, nil) }()
	}
	if err := serverscope.ApplyEnv(); err != nil {
		log.Fatal(err)
	}
	if *id == "" {
		log.Fatal("termdemo: give a pane with -pane")
	}
	c, err := client.Connect(true)
	if err != nil {
		log.Fatal(err)
	}
	if err := c.Call("subscribe", nil, nil); err != nil {
		log.Fatal(err)
	}
	set := settings.Load()
	mygo.App.WhenReady(func() {
		p := term.New(*id, client.Local{NoStart: true}, set)
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "guios2 terminal", Width: 960, Height: 600,
			Content: ui.View(func() {
				narrow := ui.NewSignal(false)
				if *narrowAfter > 0 {
					ui.Current().After(*narrowAfter, func() { narrow.Set(true) })
				}
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(8),
					s.Background(s.LightDark(s.Hex("#f3f3f7"), s.Hex("#11101a")))).Children(func() {
					p.View().Style(s.Radius(10), s.Background(s.LightDark(s.Hex("#ffffff"), s.Hex("#191925")))).
						Style(s.Width(func() s.Length {
							if narrow.Get() {
								return s.Percent(55)
							}
							return s.Fill
						}))
				})
			}),
		})
		win.OnClosed(func() { p.Close(); c.Close() })
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
