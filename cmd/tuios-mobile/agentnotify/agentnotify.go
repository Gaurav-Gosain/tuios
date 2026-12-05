// Package agentnotify shows a rich notification for an agent that waits
// for the person: what it asks, Approve and Deny buttons, and a reply typed
// in the notification itself, which the app sends on to the agent.
//
// MyGo's own notifications (mygo.NewNotification) have a title, a body and a
// tap, so this package is a MyGo plugin: Kotlin on Android, Swift on iOS
// (mygo-plugin.json), which Go calls with JSON.
package agentnotify

import (
	"context"
	"encoding/json"

	"github.com/egoist/mygo"
)

const pluginID = "tuiosnotify"

// Notice is one agent that waits.
type Notice struct {
	// ID names the notification: a new Notice with the same ID replaces it.
	ID       string `json:"id"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Session  string `json:"session"`
	Window   string `json:"window"`
	PromptID string `json:"prompt_id"`
	// Approve, Deny and Reply choose the buttons.
	Approve bool `json:"approve"`
	Deny    bool `json:"deny"`
	Reply   bool `json:"reply"`
}

// Action is what the person did in a notification.
type Action struct {
	ID       string `json:"id"`
	Session  string `json:"session"`
	Window   string `json:"window"`
	PromptID string `json:"prompt_id"`
	// Action is approve, deny or reply.
	Action string `json:"action"`
	// Text is the reply, for reply.
	Text string `json:"text"`
}

// Allow asks the person to allow notifications, once, and tells whether
// they are allowed.
func Allow(ctx context.Context) (bool, error) {
	var r struct {
		Granted bool `json:"granted"`
	}
	err := mygo.Native(pluginID).Call(ctx, "allow", nil, &r)
	return r.Granted, err
}

// Post shows n, or replaces the notification with its ID.
func Post(ctx context.Context, n Notice) error {
	return mygo.Native(pluginID).Call(ctx, "post", n, nil)
}

// Settle replaces a notification with a plain one that says body, without
// buttons, which goes away after a few seconds.
func Settle(ctx context.Context, id, title, body string) error {
	return mygo.Native(pluginID).Call(ctx, "settle", map[string]string{"id": id, "title": title, "body": body}, nil)
}

// Cancel removes a notification.
func Cancel(ctx context.Context, id string) error {
	return mygo.Native(pluginID).Call(ctx, "cancel", map[string]string{"id": id}, nil)
}

// OnAction calls fn on the main thread when the person presses a button of
// a notification or sends a reply from it.
func OnAction(fn func(Action)) (off func()) {
	return mygo.Native(pluginID).On("action", func(data []byte) {
		var a Action
		if json.Unmarshal(data, &a) == nil {
			fn(a)
		}
	})
}
