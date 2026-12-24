// Package upush is UnifiedPush on Android (N3 in the app notes): the phone
// finds a distributor, such as the ntfy app, registers with it, and gets a
// Web Push endpoint for each computer. The computer's daemon sends its
// encrypted pushes there, and the distributor hands them to the app, which
// decrypts them in Go with pushnotify.Decrypt.
//
// It is a MyGo plugin, Kotlin on Android (mygo-plugin.json). Elsewhere its
// calls fail and Watch reports nothing.
package upush

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"github.com/Gaurav-Gosain/mygo/v2"
)

const pluginID = "tuiosupush"

// Distributor is an app on the phone that delivers UnifiedPush.
type Distributor struct {
	Package string `json:"package"`
	Name    string `json:"name"`
}

// Distributors lists the distributors on the phone.
func Distributors(ctx context.Context) ([]Distributor, error) {
	var r struct {
		List []Distributor `json:"list"`
	}
	err := mygo.Native(pluginID).Call(ctx, "distributors", nil, &r)
	return r.List, err
}

// Register asks distributor for an endpoint under token, a secret of the
// app that names one registration. vapid is the daemon's VAPID public key,
// which a distributor may pass to its push server. The endpoint comes to
// Handlers.Endpoint.
func Register(ctx context.Context, distributor, token, vapid string) error {
	return mygo.Native(pluginID).Call(ctx, "register", map[string]string{"distributor": distributor, "token": token, "vapid": vapid}, nil)
}

// Unregister ends the registration of token.
func Unregister(ctx context.Context, distributor, token string) error {
	return mygo.Native(pluginID).Call(ctx, "unregister", map[string]string{"distributor": distributor, "token": token}, nil)
}

// Handlers get what the distributor sends, on the main thread. A nil
// handler is left out.
type Handlers struct {
	// Endpoint is the Web Push endpoint of a registration, new or changed.
	Endpoint func(token, endpoint string)
	// Message is one push, as the distributor delivered it. Android holds
	// the next push until Message returns, at most 9 seconds, and may end
	// the process soon after: show the push before it returns.
	Message func(token string, body []byte)
	// Failed is a registration the distributor refused, and why.
	Failed func(token, reason string)
	// Unregistered is a registration the distributor ended.
	Unregistered func(token string)
}

type event struct {
	Token    string `json:"token"`
	Endpoint string `json:"endpoint"`
	Body     string `json:"body"`
	Reason   string `json:"reason"`
	Seq      int64  `json:"seq"`
}

// Watch calls h as events come, also those that came before Go started,
// until off is called.
func Watch(h Handlers) (off func()) {
	n := mygo.Native(pluginID)
	on := func(name string, fn func(event)) func() {
		return n.On(name, func(data []byte) {
			var e event
			if json.Unmarshal(data, &e) == nil && e.Token != "" {
				fn(e)
			}
		})
	}
	var offs []func()
	if h.Endpoint != nil {
		offs = append(offs, on("endpoint", func(e event) { h.Endpoint(e.Token, e.Endpoint) }))
	}
	if h.Message != nil {
		offs = append(offs, on("message", func(e event) {
			if body, err := base64.StdEncoding.DecodeString(e.Body); err == nil {
				h.Message(e.Token, body)
			}
			go func() { _ = n.Call(context.Background(), "handled", map[string]int64{"seq": e.Seq}, nil) }()
		}))
	}
	if h.Failed != nil {
		offs = append(offs, on("failed", func(e event) { h.Failed(e.Token, e.Reason) }))
	}
	if h.Unregistered != nil {
		offs = append(offs, on("unregistered", func(e event) { h.Unregistered(e.Token) }))
	}
	go func() { _ = n.Call(context.Background(), "ready", nil, nil) }()
	return func() {
		for _, f := range offs {
			f()
		}
	}
}
