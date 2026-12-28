// Package hwinput tells the app about the input a phone or tablet has
// besides its screen (FF1 in the form factor notes): a hardware keyboard,
// a mouse or trackpad, and whether the app shares the screen in split view
// or a free window. The app hides its key bar with a keyboard, shows
// hover and right click with a pointer, and lays out for the window it has.
//
// It is a MyGo plugin, Kotlin on Android and Swift on iOS
// (mygo-plugin.json). Elsewhere Watch reports nothing.
package hwinput

import (
	"context"
	"encoding/json"

	"github.com/Gaurav-Gosain/mygo/v2"
)

const pluginID = "tuioshwinput"

// Facts is what the device has now.
type Facts struct {
	// Keyboard is set while a hardware keyboard is attached and open.
	Keyboard bool `json:"keyboard"`
	// Pointer is set while a mouse or a trackpad is attached.
	Pointer bool `json:"pointer"`
	// MultiWindow is set in split view, a free window or picture in
	// picture.
	MultiWindow bool `json:"multi_window"`
	// Model is the device's model, such as "Pixel 9".
	Model string `json:"model"`
}

// Watch calls fn on the main thread with the facts now and after each
// change, until off is called.
func Watch(fn func(Facts)) (off func()) {
	stop := mygo.Native(pluginID).On("facts", func(data []byte) {
		var f Facts
		if json.Unmarshal(data, &f) == nil {
			fn(f)
		}
	})
	go func() {
		var f Facts
		if mygo.Native(pluginID).Call(context.Background(), "start", nil, &f) == nil {
			mygo.RunOnMain(func() { fn(f) })
		}
	}()
	return stop
}
