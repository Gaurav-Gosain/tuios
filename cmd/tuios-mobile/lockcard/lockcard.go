// Package lockcard shows notifications on Android in two forms: the full one,
// which a locked screen never shows, and a short one, which shows only while
// the device is locked. The system can tell an app late that the screen
// locked, so the full form is hidden from the start.
//
// It is a MyGo plugin, Kotlin on Android (mygo-plugin.json). Elsewhere Here is
// false.
package lockcard

import (
	"context"
	"log"
	"runtime"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
)

const pluginID = "tuioslock"

const callWait = 5 * time.Second

type button struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Hint   string `json:"hint,omitempty"`
	Unlock bool   `json:"unlock,omitempty"`
	Open   bool   `json:"open,omitempty"`
}

type card struct {
	Title   string   `json:"title"`
	Where   string   `json:"where,omitempty"`
	Body    string   `json:"body"`
	Silent  bool     `json:"silent,omitempty"`
	Level   int      `json:"level"`
	Buttons []button `json:"buttons,omitempty"`
}

func cardOf(o mygo.NotificationOptions) *card {
	c := &card{Title: o.Title, Where: o.Subtitle, Body: o.Body, Silent: o.Silent}
	switch o.Level {
	case mygo.NotificationPassive:
		c.Level = 1
	case mygo.NotificationTimeSensitive:
		c.Level = 2
	}
	for _, a := range o.Actions {
		b := button{ID: a.ID, Title: a.Title, Unlock: a.Authenticate, Open: a.Foreground}
		if a.Input != nil {
			b.Hint = a.Input.Placeholder
		}
		c.Buttons = append(c.Buttons, b)
	}
	return c
}

// Here reports whether this system has the two forms.
func Here() bool { return runtime.GOOS == "android" }

// Show shows full while the device is unlocked and locked while it is locked.
// With a nil locked, the locked screen shows nothing.
func Show(full mygo.NotificationOptions, locked *mygo.NotificationOptions) error {
	args := struct {
		ID     string `json:"id"`
		Full   *card  `json:"full"`
		Locked *card  `json:"locked,omitempty"`
	}{ID: full.ID, Full: cardOf(full)}
	if locked != nil {
		args.Locked = cardOf(*locked)
	}
	return call("show", args)
}

// Close removes both forms of the notification id.
func Close(id string) {
	if err := call("close", map[string]string{"id": id}); err != nil {
		log.Printf("lockcard: close: %v", err)
	}
}

func call(method string, args any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	return mygo.Native(pluginID).Call(ctx, method, args, nil)
}
