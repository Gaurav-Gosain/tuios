//go:build js

// Command playwasm runs the TML playground in a web page as WebAssembly.
// Only the playground page loads it, so the gallery stays small. The page
// calls playStart(cols, rows, theme, write) in the way the gallery page
// calls galleryStart. It returns an object with input(bytes), resize(cols,
// rows), redraw(cols, rows) and setDocument(text). setDocument draws a TML
// document and returns the check report as JSON. tmlCheck(text) returns the
// report without a terminal.
package main

import (
	"syscall/js"

	"tuios.dev/ui/examples/live/play"
)

func main() {
	js.Global().Set("playStart", js.FuncOf(start))
	js.Global().Set("tmlCheck", js.FuncOf(func(_ js.Value, a []js.Value) any {
		_, r := play.Check([]byte(a[0].String()))
		return r.JSON()
	}))
	select {}
}

func start(_ js.Value, args []js.Value) any {
	cols, rows, theme, write := args[0].Int(), args[1].Int(), args[2].String(), args[3]
	p := play.Start(cols, rows, theme, func(b []byte) {
		u := js.Global().Get("Uint8Array").New(len(b))
		js.CopyBytesToJS(u, b)
		write.Invoke(u)
	})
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
