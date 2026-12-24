// Package livecard keeps one notification on Android while agents work, and
// keeps the app awake for its link during that time. The notification belongs
// to a foreground service, so both end together. Android 16 can show it as a
// Live Update.
//
// It is a MyGo plugin, Kotlin on Android (mygo-plugin.json). Elsewhere Here is
// false.
package livecard

import (
	"context"
	"runtime"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
)

const pluginID = "tuioslive"

const callWait = 5 * time.Second

const (
	// ID is the id of the card in the calls of mygo.App about notifications.
	ID = "tuios:live"
	// Hide is the action of a person who takes the card away.
	Hide = "hide"
)

// Card is what the notification says.
type Card struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Short is the body on a locked screen. Hidden keeps the card off it.
	Short  string `json:"short"`
	Hidden bool   `json:"hidden,omitempty"`
	Chip   string `json:"chip"`
	// Mood is works, needs, ended, stopped or lost.
	Mood string `json:"mood,omitempty"`
	// Since is the start of a timer, unix milliseconds, or 0.
	Since int64 `json:"since,omitempty"`
	// Urgent shows the change also while the screen is off.
	Urgent bool `json:"urgent,omitempty"`
}

// Here reports whether this system has the card.
func Here() bool { return runtime.GOOS == "android" }

// Start shows c and keeps the app awake. Android lets an app do that only
// while it is on the screen, as it leaves it, or after a touch on one of its
// notifications.
func Start(c Card) error { return call("start", c) }

// Update changes the card.
func Update(c Card) error { return call("update", c) }

// End lets the app sleep. last stays as an ordinary notification. It is nil
// when nothing stays.
func End(last *Card) error {
	return call("end", struct {
		Last *Card `json:"last,omitempty"`
	}{last})
}

func call(method string, args any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	return mygo.Native(pluginID).Call(ctx, method, args, nil)
}
