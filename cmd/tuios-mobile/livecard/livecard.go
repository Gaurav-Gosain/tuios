// Package livecard keeps one card outside the app while agents work.
//
// On Android it is a notification of a foreground service, which keeps the app
// awake for its link, so both end together. Android 16 can show it as a Live
// Update. On iOS it is a Live Activity on the Lock Screen and in the Dynamic
// Island. iOS stops the app soon after it leaves the screen, and the card then
// says when it was last right.
//
// It is a MyGo plugin, Kotlin on Android and Swift on iOS (mygo-plugin.json).
// The widget that draws the Live Activity is in widget. Elsewhere Here is
// false.
package livecard

import (
	"context"
	_ "embed"
	"encoding/json"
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
	// Link is the address that a touch on the card opens on iOS.
	Link = "tuios://live"
)

// Card is what the notification says. Go decides all of it, and the system
// parts draw it.
type Card struct {
	// Look is Task, List or Tilly.
	Look Look `json:"look"`
	// Agents are at most MostAgents, the one that needs the person most first.
	// More is how many are left out.
	Agents []Agent `json:"agents"`
	More   int     `json:"more,omitempty"`
	// Full lets a locked screen show the work: step, say, plan, command and
	// changes. Without it, it shows only who and what kind.
	Full bool `json:"full,omitempty"`
	// Grey picks the set of colours without a hue.
	Grey bool `json:"grey,omitempty"`

	// Title and Side are the two texts over the list: "1 needs you" and
	// "2 at work".
	Title string `json:"title"`
	Side  string `json:"side,omitempty"`
	// Body is all of it in lines, for a system that draws no look.
	Body string `json:"body"`
	// Short is the body on a locked screen. Hidden keeps the card off it.
	Short  string `json:"short"`
	Hidden bool   `json:"hidden,omitempty"`
	Chip   string `json:"chip"`
	// Mood is the state that matters most of all.
	Mood State `json:"mood,omitempty"`
	// Since is the start of a timer, unix milliseconds, or 0.
	Since int64 `json:"since,omitempty"`
	// Urgent shows the change also while the screen is off.
	Urgent bool `json:"urgent,omitempty"`
	// Alert makes this change of the card call the person, with light and sound,
	// as a notification does.
	Alert *Alert `json:"alert,omitempty"`
}

// Alert is what a watch says when the card calls the person.
type Alert struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Here reports whether this system has the card.
func Here() bool { return runtime.GOOS == "android" || runtime.GOOS == "ios" }

// Lines is how many agents the card has room for.
func Lines() int {
	if runtime.GOOS == "ios" {
		return 3
	}
	return 5
}

// Adopt takes over the Live Activity that an earlier run of the app started, and
// reports whether there is one. Only iOS has it.
func Adopt() (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var out struct {
		Running bool `json:"running"`
	}
	err := mygo.Native(pluginID).Call(ctx, "adopt", nil, &out)
	return out.Running, err
}

// OnHide calls fn on the main thread when the person takes the card away on
// iOS. On Android this is the action Hide of the notification ID.
func OnHide(fn func()) (off func()) {
	return mygo.Native(pluginID).On(Hide, func([]byte) { fn() })
}

// OnAnswer calls fn on the main thread when the person answers a question on the
// card on iOS: with the ID of the Ask, and Allow or Deny. On Android this is an
// action of the notification ID.
func OnAnswer(fn func(ask, answer string)) (off func()) {
	return mygo.Native(pluginID).On("answer", func(data []byte) {
		var in struct {
			ID     string `json:"id"`
			Action string `json:"action"`
		}
		if json.Unmarshal(data, &in) == nil && in.ID != "" && (in.Action == Allow || in.Action == Deny) {
			fn(in.ID, in.Action)
		}
	})
}

// Answered ends the time that iOS gives the app for an answer of OnAnswer. ask
// is its ID. Call it also when nothing was sent.
func Answered(ask string) error {
	return call("answered", struct {
		ID string `json:"id"`
	}{ask})
}

// Start shows c, and keeps the app awake on Android. An app can do that only
// while it is on the screen or as it leaves it, on Android also after a touch on
// one of its notifications.
func Start(c Card) error {
	if runtime.GOOS != "android" {
		return call("start", c)
	}
	return call("start", struct {
		Card
		Face []byte `json:"face"`
	}{c, tillyPNG})
}

//go:embed tilly.png
var tillyPNG []byte

// Update changes the card.
func Update(c Card) error { return call("update", c) }

// End lets the app sleep. last stays, as an ordinary notification on Android and
// for up to 4 hours on the Lock Screen of iOS. It is nil when nothing stays.
func End(last *Card) error {
	return call("end", struct {
		Last *Card `json:"last,omitempty"`
	}{last})
}

// Lowered reports whether Android shows the card as an ordinary notification,
// because live notifications are off for the app.
func Lowered() bool {
	if runtime.GOOS != "android" {
		return false
	}
	var out struct {
		Lowered bool `json:"lowered"`
	}
	return ask("lowered", nil, &out) == nil && out.Lowered
}

// Raise opens the settings of Android that turn live notifications on.
func Raise() error { return call("raise", nil) }

func call(method string, args any) error { return ask(method, args, nil) }

func ask(method string, args, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	return mygo.Native(pluginID).Call(ctx, method, args, out)
}
