// Package fold tells the app the posture of a foldable and where its
// hinge is (FF2 in the form factor notes): flat, half open as a book, or
// half open on a table, and the hinge's bounds in the window, in DIPs. The
// app keeps text and buttons off a separating hinge, puts the list and the
// pane on its two sides as a book, and the pane above and the keys below
// on a table.
//
// It is a MyGo plugin, Kotlin on Android with Jetpack WindowManager
// (mygo-plugin.json). Elsewhere Watch reports nothing.
package fold

import (
	"context"
	"encoding/json"

	"github.com/Gaurav-Gosain/mygo/v2"
)

const pluginID = "tuiosfold"

// Posture is how the device is folded.
type Posture string

const (
	// Flat is a phone, a tablet, or a foldable open flat or shut.
	Flat Posture = "flat"
	// Book is half open with a vertical hinge.
	Book Posture = "book"
	// Tabletop is half open with a horizontal hinge.
	Tabletop Posture = "tabletop"
)

// State is the fold now.
type State struct {
	Posture Posture `json:"posture"`
	// X, Y, W and H are the hinge in the window, in DIPs. All zero
	// without a fold in the window.
	X float32 `json:"x"`
	Y float32 `json:"y"`
	W float32 `json:"w"`
	H float32 `json:"h"`
	// Separating is set when the hinge splits the screen in two, as a
	// half open fold or a physical gap does.
	Separating bool `json:"separating"`
}

// Watch calls fn on the main thread with the fold now and after each
// change, until off is called.
func Watch(fn func(State)) (off func()) {
	stop := mygo.Native(pluginID).On("state", func(data []byte) {
		var s State
		if json.Unmarshal(data, &s) == nil {
			fn(s)
		}
	})
	go func() { _ = mygo.Native(pluginID).Call(context.Background(), "start", nil, nil) }()
	return stop
}
