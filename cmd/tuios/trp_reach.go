package main

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

var connectNotices chan string

func dialTRP(ctx context.Context, t trpclient.Target, opts trpclient.Options, notices chan string) (*trpclient.Client, error) {
	opts.Addr, opts.Build = t.DialAddr(), version
	if err := opts.UseRelays(t); err != nil {
		return nil, err
	}
	if notices != nil {
		opts.OnConnect = func(status string) {
			select {
			case notices <- status:
			default:
			}
		}
	}
	return trpclient.Dial(ctx, opts)
}

func forwardConnectNotices(p *tea.Program) func() {
	ch := connectNotices
	if ch == nil {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case text := <-ch:
				p.Send(app.NotificationMsg{Message: text + ".", Type: "info", Duration: 10 * time.Second})
			}
		}
	}()
	return func() { close(done) }
}
