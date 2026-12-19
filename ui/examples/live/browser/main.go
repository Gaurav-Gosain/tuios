//go:build js

// Command browser runs the gallery in a web page as WebAssembly, so keys
// never leave the page. The page calls galleryStart(cols, rows, write, opts),
// where write gets the terminal output as a Uint8Array. opts may name the
// first page and the theme: {page: "dialog", theme: "light"}. It returns an
// object with input(bytes), resize(cols, rows) and redraw(cols, rows).
// redraw draws the whole screen again, for a new terminal. write gets null
// when the program ends.
package main

import (
	"context"
	"io"
	"syscall/js"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/ui/examples/gallery/app"
)

func main() {
	js.Global().Set("galleryStart", js.FuncOf(start))
	select {}
}

type output struct{ write js.Value }

func (o output) Write(p []byte) (int, error) {
	u := js.Global().Get("Uint8Array").New(len(p))
	js.CopyBytesToJS(u, p)
	o.write.Invoke(u)
	return len(p), nil
}

func start(_ js.Value, args []js.Value) any {
	cols, rows, write := args[0].Int(), args[1].Int(), args[2]
	var opts []app.Option
	if len(args) > 3 && args[3].Type() == js.TypeObject {
		if p := args[3].Get("page"); p.Type() == js.TypeString {
			opts = append(opts, app.WithPage(p.String()))
		}
		if t := args[3].Get("theme"); t.Type() == js.TypeString {
			opts = append(opts, app.WithTheme(t.String()))
		}
	}
	in, inw := io.Pipe()
	keys := make(chan []byte, 1024)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			select {
			case b := <-keys:
				if _, err := inw.Write(b); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	p := app.NewProgram(ctx, in, output{write}, cols, rows, opts...)
	go func() {
		p.Run()
		cancel()
		in.Close()
		write.Invoke(js.Null())
	}()
	api := js.Global().Get("Object").New()
	api.Set("input", js.FuncOf(func(_ js.Value, a []js.Value) any {
		b := make([]byte, a[0].Length())
		js.CopyBytesToGo(b, a[0])
		select {
		case keys <- b:
		default:
		}
		return nil
	}))
	api.Set("resize", js.FuncOf(func(_ js.Value, a []js.Value) any {
		w, h := a[0].Int(), a[1].Int()
		go p.Send(bt.WindowSizeMsg{Width: w, Height: h})
		return nil
	}))
	api.Set("redraw", js.FuncOf(func(_ js.Value, a []js.Value) any {
		w, h := a[0].Int(), a[1].Int()
		go func() {
			p.Send(bt.WindowSizeMsg{Width: w, Height: h})
			p.Send(bt.ClearScreen())
		}()
		return nil
	}))
	return api
}
