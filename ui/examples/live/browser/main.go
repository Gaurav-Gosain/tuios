//go:build js

// Command browser runs the gallery in a web page as WebAssembly, so keys
// never leave the page. The page calls galleryStart(cols, rows, write),
// where write gets the terminal output as a Uint8Array. It returns an
// object with input(bytes), resize(cols, rows) and redraw(cols, rows).
// redraw draws the whole screen again, for a new terminal. write gets null
// when the program ends.
//
// The playground page calls playStart(cols, rows, theme, write) in the same
// way. Its object also has setDocument(text), which draws a TML document
// and returns the check report as JSON. tmlCheck(text) returns the report
// without a terminal.
package main

import (
	"context"
	"io"
	"syscall/js"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/ui/examples/gallery/app"
	"tuios.dev/ui/examples/live/play"
)

func main() {
	js.Global().Set("galleryStart", js.FuncOf(start))
	js.Global().Set("playStart", js.FuncOf(startPlay))
	js.Global().Set("tmlCheck", js.FuncOf(func(_ js.Value, a []js.Value) any {
		_, r := play.Check([]byte(a[0].String()))
		return r.JSON()
	}))
	select {}
}

type output struct{ write js.Value }

func (o output) Write(p []byte) (int, error) {
	o.send(p)
	return len(p), nil
}

func (o output) send(p []byte) {
	u := js.Global().Get("Uint8Array").New(len(p))
	js.CopyBytesToJS(u, p)
	o.write.Invoke(u)
}

func start(_ js.Value, args []js.Value) any {
	cols, rows, write := args[0].Int(), args[1].Int(), args[2]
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
	p := app.NewProgram(ctx, in, output{write}, cols, rows)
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

func startPlay(_ js.Value, args []js.Value) any {
	cols, rows, theme, write := args[0].Int(), args[1].Int(), args[2].String(), args[3]
	p := play.Start(cols, rows, theme, output{write}.send)
	api := js.Global().Get("Object").New()
	api.Set("input", js.FuncOf(func(_ js.Value, a []js.Value) any {
		b := make([]byte, a[0].Length())
		js.CopyBytesToGo(b, a[0])
		p.Input(b)
		return nil
	}))
	api.Set("resize", js.FuncOf(func(_ js.Value, a []js.Value) any {
		p.Resize(a[0].Int(), a[1].Int())
		return nil
	}))
	api.Set("redraw", js.FuncOf(func(_ js.Value, a []js.Value) any {
		p.Redraw(a[0].Int(), a[1].Int())
		return nil
	}))
	api.Set("setDocument", js.FuncOf(func(_ js.Value, a []js.Value) any {
		return p.SetDocument([]byte(a[0].String())).JSON()
	}))
	return api
}
