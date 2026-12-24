// Package devnet gives the tailnet node in the app what only the Java side of
// Android has: the network interfaces of the device, and the interface of the
// default route. It also shows the sign-in page over the app, in a tab of the
// browser, and closes it when the sign-in is done.
//
// It is a MyGo plugin, Kotlin on Android (mygo-plugin.json). Elsewhere Go
// reads the interfaces itself, and the page opens in the browser.
package devnet

import (
	"context"
	"encoding/json"
	"runtime"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
)

const pluginID = "tuiosdevnet"

const askWait = 3 * time.Second

func native() bool { return runtime.GOOS == "android" }

// Needed reports whether the system hides the interfaces from Go.
func Needed() bool { return native() }

// Interfaces lists the network interfaces, one on each line, as
// tailnet.UseInterfaces reads them. It must not run on the main thread.
func Interfaces() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), askWait)
	defer cancel()
	var list string
	err := mygo.Native(pluginID).Call(ctx, "interfaces", nil, &list)
	return list, err
}

// WatchRoute calls fn on the main thread with the interface of the default
// route, now and after each change of the network. The name is empty while
// there is no network.
func WatchRoute(fn func(name string)) (off func()) {
	if !native() {
		return func() {}
	}
	stop := mygo.Native(pluginID).On("route", func(data []byte) {
		var name string
		if json.Unmarshal(data, &name) == nil {
			fn(name)
		}
	})
	go func() { _ = mygo.Native(pluginID).Call(context.Background(), "watch", nil, nil) }()
	return stop
}

// Open shows the page at url over the app.
func Open(url string) error {
	if !native() {
		return mygo.Shell.OpenExternal(url)
	}
	ctx, cancel := context.WithTimeout(context.Background(), askWait)
	defer cancel()
	return mygo.Native(pluginID).Call(ctx, "open", map[string]string{"url": url}, nil)
}

// Back closes the page of Open and shows the app. Android allows it only
// while the page is in the task of the app, as a browser tab of Open is.
func Back() error {
	if !native() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), askWait)
	defer cancel()
	return mygo.Native(pluginID).Call(ctx, "back", nil, nil)
}
