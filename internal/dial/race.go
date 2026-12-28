package dial

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"

	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

// Stagger is how long Race waits for one address before it also tries the
// next one.
const Stagger = 300 * time.Millisecond

// AddrError is why one address did not work.
type AddrError struct {
	Addr string
	Err  error
}

func (e *AddrError) Error() string { return e.Addr + ": " + e.Err.Error() }

// Unwrap returns the reason.
func (e *AddrError) Unwrap() error { return e.Err }

// Race calls try for each address in turn and returns the first result that
// works, with its address. The next address starts after stagger, or at once
// when an attempt fails. The attempts that lose get a cancelled context, and
// drop closes a result that comes too late. The error joins one AddrError for
// each address.
func Race[T any](ctx context.Context, addrs []string, stagger time.Duration, try func(ctx context.Context, addr string) (T, error), drop func(T)) (T, string, error) {
	type result struct {
		v    T
		addr string
		err  error
	}
	var zero T
	if len(addrs) == 0 {
		return zero, "", errors.New("no address to connect to")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan result, len(addrs))
	next, running := 0, 0
	start := func() {
		addr := addrs[next]
		next++
		running++
		go func() {
			v, err := try(ctx, addr)
			results <- result{v, addr, err}
		}()
	}
	start()
	timer := time.NewTimer(stagger)
	defer timer.Stop()
	var errs []error
	for {
		select {
		case r := <-results:
			running--
			if r.err == nil {
				go func(n int) {
					for range n {
						if late := <-results; late.err == nil {
							drop(late.v)
						}
					}
				}(running)
				return r.v, r.addr, nil
			}
			errs = append(errs, &AddrError{r.addr, r.err})
			if next < len(addrs) && ctx.Err() == nil {
				start()
				timer.Reset(stagger)
			} else if running == 0 {
				return zero, "", errors.Join(errs...)
			}
		case <-timer.C:
			if next < len(addrs) && ctx.Err() == nil {
				start()
				timer.Reset(stagger)
			}
		}
	}
}

// First returns addrs with first at the front, without empty entries and
// without repeats.
func First(first string, addrs []string) []string {
	out := make([]string, 0, len(addrs)+1)
	for _, a := range append([]string{first}, addrs...) {
		if a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// Fault is the class of a failed connection, for the words on the screen.
type Fault string

// The faults. An empty Fault is a failure that is none of them.
const (
	// FaultUnreachable is a computer that no address reaches: this device is
	// on another network, or the computer is off.
	FaultUnreachable Fault = "unreachable"
	// FaultRefused is a machine that answered and has no server on the port.
	FaultRefused Fault = "refused"
	// FaultHostKey is a machine that showed another host key than the pinned
	// one: another machine has the address, or the computer has a new key.
	FaultHostKey Fault = "host_key"
	// FaultAuth is a computer that does not take the device's key.
	FaultAuth Fault = "auth"
	// FaultVersion is a computer whose tuios speaks another protocol version.
	FaultVersion Fault = "version"
	// FaultNoTuios is a computer that took the key, and whose tuios refused
	// the connection or did not answer on it.
	FaultNoTuios Fault = "no_tuios"
	// FaultNoDaemon is a computer that has tuios and does not run it, and
	// FaultNoProgram one on which the link finds no tuios.
	FaultNoDaemon  Fault = "no_daemon"
	FaultNoProgram Fault = "no_program"
)

// FaultOf returns the class of err. When the addresses of a Race failed for
// different reasons, the one that says most about the computer wins.
func FaultOf(err error) Fault {
	if err == nil {
		return ""
	}
	if _, ok := errors.AsType[*daemonclient.ProtocolMismatchError](err); ok {
		return FaultVersion
	}
	if _, ok := errors.AsType[*HelloError](err); ok || errors.Is(err, daemonclient.ErrNoHello) {
		return FaultNoTuios
	}
	if _, ok := errors.AsType[*trpclient.StreamRefusedError](err); ok {
		return FaultNoTuios
	}
	if down, ok := errors.AsType[*federation.UnreachableError](err); ok {
		switch down.Status {
		case federation.StatusNoDaemon:
			return FaultNoDaemon
		case federation.StatusNoBinary:
			return FaultNoProgram
		case federation.StatusIncompatible:
			return FaultVersion
		}
	}
	var netErr net.Error
	switch {
	case strings.Contains(err.Error(), "unable to authenticate"), errors.Is(err, session.ErrRefused):
		return FaultAuth
	case errors.Is(err, ErrHostKeyChanged), errors.Is(err, transport.ErrPinMismatch):
		return FaultHostKey
	case errors.Is(err, syscall.ECONNREFUSED):
		return FaultRefused
	case errors.As(err, &netErr), errors.Is(err, context.DeadlineExceeded):
		return FaultUnreachable
	}
	return ""
}

var tailnetRange = netip.MustParsePrefix("100.64.0.0/10")

// OnTailnet reports whether addr, a host or host:port, is an address of a
// Tailscale network.
func OnTailnet(addr string) bool {
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return tailnetRange.Contains(ip.Unmap())
	}
	return strings.HasSuffix(strings.TrimSuffix(strings.ToLower(host), "."), ".ts.net")
}

// Route names the way out of this device to the internet, to a tailnet and to
// each address of addrs that is an IP address. It changes when the network
// changes. It sends nothing.
func Route(addrs []string) string {
	hosts := []string{"192.0.2.1", "100.100.100.100", "2001:db8::1"}
	for _, a := range addrs {
		if h, _, err := net.SplitHostPort(a); err == nil && net.ParseIP(h) != nil {
			hosts = append(hosts, h)
		}
	}
	var b strings.Builder
	for _, h := range hosts {
		if c, err := net.Dial("udp", net.JoinHostPort(h, "9")); err == nil {
			if host, _, err := net.SplitHostPort(c.LocalAddr().String()); err == nil {
				b.WriteString(host)
			}
			_ = c.Close()
		}
		b.WriteByte(' ')
	}
	return b.String()
}
