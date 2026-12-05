package client

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// HostReport is a linked machine as list-hosts reports it.
type HostReport = daemonclient.HostReport

// Link states, as list-hosts says them.
const (
	HostUp           = daemonclient.HostUp
	HostConnecting   = daemonclient.HostConnecting
	HostReconnecting = daemonclient.HostReconnecting
	HostUnreachable  = daemonclient.HostUnreachable
	HostNoDaemon     = daemonclient.HostNoDaemon
	HostNoTuios      = daemonclient.HostNoTuios
	HostIncompatible = daemonclient.HostIncompatible
	HostSignIn       = daemonclient.HostSignIn
)

// Hosts lists the machines the daemon links, in its order, and this
// machine's own load.
func (c *Client) Hosts() ([]HostReport, HostReport, error) {
	raw, err := c.verb("list-hosts", nil)
	if err != nil {
		return nil, HostReport{}, err
	}
	var res struct {
		Hosts []HostReport `json:"hosts"`
		Load  *HostReport  `json:"load"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, HostReport{}, err
	}
	var local HostReport
	if res.Load != nil {
		local = *res.Load
	}
	return res.Hosts, local, nil
}

// RetryHost has the daemon dial a host's link again now.
func (c *Client) RetryHost(name string) error {
	_, err := c.verb("retry-host", map[string]any{"host": name})
	return err
}

// WatchHosts calls fn once a burst of host-changed events settles, on a
// connection of its own, until the client closes or the connection ends.
// Nothing polls here: a load moves without an event, so the app asks again
// on its own slow clock.
func (c *Client) WatchHosts(fn func()) {
	go func() {
		vc, err := c.dial()
		if err != nil {
			return
		}
		defer vc.Close()
		go func() {
			<-c.closed
			vc.Close()
		}()
		if _, err := vc.Call("subscribe", map[string]any{"types": []string{"host-changed"}}); err != nil {
			return
		}
		kick := make(chan struct{}, 1)
		go func() {
			for {
				select {
				case <-kick:
				case <-c.closed:
					return
				}
				time.Sleep(50 * time.Millisecond)
				select {
				case <-kick:
				default:
				}
				fn()
			}
		}()
		for {
			if _, err := vc.ReadEventLine(0); err != nil {
				return
			}
			select {
			case kick <- struct{}{}:
			default:
			}
		}
	}()
}
