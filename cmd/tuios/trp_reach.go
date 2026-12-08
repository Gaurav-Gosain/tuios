package main

import (
	"context"
	"crypto/ed25519"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuios.dev/trp/reach"
	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
)

var connectNotices chan string

const reachKeyFile = "reach_key"

func targetAddr(t trpclient.Target) string {
	if t.Host == "" {
		return ""
	}
	return t.Addr()
}

func targetName(t trpclient.Target) string {
	if t.Host == "" {
		return t.Node.String()
	}
	return t.Addr()
}

func configRelays() ([]reach.Relay, error) {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return nil, err
	}
	out := make([]reach.Relay, 0, len(cfg.TRP.Reach.Relays))
	for _, r := range cfg.TRP.Reach.Relays {
		rl := reach.Relay{URL: r.URL}
		if r.Pin != "" {
			pin, err := transport.ParsePin(r.Pin)
			if err != nil {
				return nil, errfmt.Errorf("the pin of the relay %s in [trp.reach] is not valid: %w", r.URL, err)
			}
			rl.Pin = pin
		}
		out = append(out, rl)
	}
	return out, nil
}

func reachOptions(t trpclient.Target, opts *trpclient.Options) error {
	configured, err := configRelays()
	if err != nil {
		return err
	}
	pins := map[string]transport.Pin{}
	for _, r := range configured {
		if u, err := relay.NormalizeURL(r.URL); err == nil {
			pins[u] = r.Pin
		}
	}
	if !t.Node.IsZero() {
		opts.Node = t.Node
		k, _, err := trpclient.LookupNode(t.Node)
		if err != nil {
			return err
		}
		for _, u := range k.Relays {
			norm, err := relay.NormalizeURL(u)
			if err != nil {
				continue
			}
			opts.Relays = append(opts.Relays, reach.Relay{URL: norm, Pin: pins[norm]})
		}
		if len(opts.Relays) == 0 && t.Host == "" {
			opts.Relays = configured
		}
		if len(opts.Relays) > reach.MaxRelays {
			opts.Relays = opts.Relays[:reach.MaxRelays]
		}
		if opts.Ticket, err = trpclient.LookupTicket(t.Node); err != nil {
			return err
		}
	}
	if len(opts.Relays) == 0 && len(configured) == 0 {
		return nil
	}
	seed, err := trpinfo.Secret(reachKeyFile, ed25519.SeedSize)
	if err != nil {
		return errfmt.Errorf("cannot read the relay key of this client: %w", err)
	}
	opts.RelayKey = ed25519.NewKeyFromSeed(seed)
	return nil
}

func dialTRP(ctx context.Context, t trpclient.Target, pin transport.Pin, logf func(string, ...any), notices chan string) (*trpclient.Client, error) {
	opts := trpclient.Options{Addr: targetAddr(t), Pin: pin, Build: version, Logf: logf}
	if err := reachOptions(t, &opts); err != nil {
		return nil, err
	}
	if opts.Addr == "" && len(opts.Relays) == 0 {
		return nil, errfmt.Errorf("no address and no relay is kept for the node %s. Connect to the server once by its address, then tuios keeps the node", t.Node)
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
