package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/charmbracelet/x/ansi"
)

const routeCheckBudget = 20 * time.Second

func checkHostRoute(w io.Writer, h federation.Host) *federation.RouteCheck {
	opt, on := tailnetOptions()
	if !on {
		return nil
	}
	machine := ""
	if h.Transport == federation.TransportTRP {
		machine, _, _ = net.SplitHostPort(trpclient.LinkAddr(h))
	}
	ctx, cancel := context.WithTimeout(context.Background(), routeCheckBudget)
	defer cancel()
	if r := federation.FindRoute(ctx, h, machine, opt.Socket); r.Relayed() {
		_, _ = fmt.Fprintln(w, "Tailscale uses a relay now. tuios looks for a direct path for some seconds.")
	}
	return federation.CheckRoute(ctx, h, machine, opt.Socket)
}

func writeHostRoute(w io.Writer, host string, c *federation.RouteCheck) {
	switch {
	case c == nil:
	case c.Relayed():
		_, _ = fmt.Fprintln(w, federation.RelaySentence(host, c.Via))
		for _, l := range c.Advice(host) {
			_, _ = fmt.Fprintln(w, "  "+l)
		}
	default:
		_, _ = fmt.Fprintf(w, "Tailscale has a direct path to %s.\n", host)
	}
}

func relayNote(r *copyRow, width int) []string {
	if r.Relay == nil {
		return nil
	}
	host := shown(r.Relay.Host)
	text := federation.RelaySentence(host, r.Relay.Via) + "\n" + federation.RelayAdvice(host)
	if width > 0 {
		text = ansi.Wrap(text, width, "")
	}
	return strings.Split(text, "\n")
}
