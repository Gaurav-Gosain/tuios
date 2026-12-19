package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/fwdlist"
	"github.com/Gaurav-Gosain/tuios/internal/netutil"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const forwardMaxConns = 64

var forwardUntilStdinCloses bool

func newForwardCmd() *cobra.Command {
	var local int
	var addrFile string
	cmd := &cobra.Command{
		Use:   "forward HOST:PORT [--local PORT]",
		Short: "Reach a port on a linked machine from this machine",
		Long: `Reach a TCP port on a linked machine from this machine, through the link.

tuios forward build:8080 listens on 127.0.0.1 here. Each connection to it
reaches port 8080 on the loopback of build (127.0.0.1, then ::1). The bytes go
through the link to build, so you do not need ssh -L.

The first line on stdout is the local address, for example 127.0.0.1:8080.
The forward keeps running after it, so a script reads the address from
--addr-file instead of a pipe. Without --local, the forward uses the same
port when it is free here, and any free port when it is not. --local 0
always takes any free port. The forward runs until you stop it with Ctrl+C.

At its start, the forward makes one test connection to the far port and
closes it at once. A program on that port sees one short connection.

The forward listens only on this machine's loopback. On Linux, it closes a
connection from another user at once. The policy of build for this machine
must allow open, as for run --host.

The Ports list of tuios shows the forward, with the pane that ran it, and can
stop it.`,
		Example: `  tuios forward build:8080
  tuios forward build:5173 --local 3000
  tuios forward build:8081 --local 0 --addr-file /tmp/fwd.addr &`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, port, err := parseForwardTarget(args[0])
			if err != nil {
				return err
			}
			return runForward(cmd.OutOrStdout(), host, port, local, addrFile)
		},
	}
	cmd.Flags().IntVar(&local, "local", -1, "the port to listen on here: 0 for any free port (default: the same port when it is free)")
	cmd.Flags().StringVar(&addrFile, "addr-file", "", "also write the local address to this file once the forward listens")
	cmd.Flags().BoolVar(&forwardUntilStdinCloses, "until-stdin-closes", false, "stop when stdin closes, for a program that starts the forward and holds its stdin")
	_ = cmd.Flags().MarkHidden("until-stdin-closes")
	return cmd
}

func parseForwardTarget(arg string) (string, int, error) {
	host, p, ok := strings.Cut(arg, ":")
	if !ok || host == "" || p == "" {
		return "", 0, errfmt.Errorf("give the host and the port as HOST:PORT, for example build:8080, not %q", arg)
	}
	port, err := strconv.Atoi(p)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, errfmt.Errorf("the port in %q must be a number from 1 to 65535", arg)
	}
	return host, port, nil
}

type forwardSpec struct {
	label    string
	port     int
	local    int
	addrFile string
	dial     func(ctx context.Context) (io.ReadWriteCloser, error)
	explain  func(error) error
}

func runForward(out io.Writer, host string, port, local int, addrFile string) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	probe, err := session.DialHostPort(host, version, port)
	if err != nil {
		return forwardDialError(host, err)
	}
	_ = probe.Close()
	return serveForward(out, forwardSpec{
		label: host, port: port, local: local, addrFile: addrFile,
		dial: func(context.Context) (io.ReadWriteCloser, error) {
			return session.DialHostPort(host, version, port)
		},
		explain: func(err error) error { return forwardDialError(host, err) },
	})
}

func serveForward(out io.Writer, fs forwardSpec) error {
	port, local, addrFile := fs.port, fs.local, fs.addrFile
	ln, err := listenForward(port, local)
	if err != nil {
		return err
	}
	addr := ln.Addr().(*net.TCPAddr)
	lns := []net.Listener{ln}
	if ln6, err := net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(addr.Port))); err == nil {
		lns = append(lns, ln6)
	}
	if addrFile != "" {
		tmp := addrFile + ".tmp"
		if err := os.WriteFile(tmp, []byte(addr.String()+"\n"), 0o600); err != nil {
			return errfmt.Errorf("cannot write the address to %s: %w", addrFile, err)
		}
		if err := os.Rename(tmp, addrFile); err != nil {
			return errfmt.Errorf("cannot write the address to %s: %w", addrFile, err)
		}
	}
	fmt.Fprintln(out, addr.String())
	fmt.Fprintf(os.Stderr, "Forwarding %s to port %d on %s. Press Ctrl+C to stop.\n", addr, port, fs.label)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if forwardUntilStdinCloses {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}
	unlist, err := fwdlist.Serve(ctx, fwdlist.Dir(), fwdlist.Record{
		Host: fs.label, Port: port, Local: addr.Port, V6: len(lns) > 1,
		Pane: os.Getenv(envvars.PaneID), Session: os.Getenv(envvars.Session),
		PID: os.Getpid(),
	}, stop)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tuios forward: the ports list of tuios does not show this forward: %v\n", err)
	}
	defer unlist()
	slots := make(chan struct{}, forwardMaxConns)
	var wg sync.WaitGroup
	for _, l := range lns {
		wg.Go(func() { acceptForward(ctx, l, fs, slots) })
	}
	<-ctx.Done()
	for _, l := range lns {
		_ = l.Close()
	}
	wg.Wait()
	return nil
}

func listenForward(port, local int) (net.Listener, error) {
	if local >= 0 {
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(local)))
		if err != nil {
			return nil, errfmt.Errorf("cannot listen on 127.0.0.1:%d here: %w", local, err)
		}
		return ln, nil
	}
	if ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil {
		return ln, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, errfmt.Errorf("cannot listen on 127.0.0.1 here: %w", err)
	}
	return ln, nil
}

func acceptForward(ctx context.Context, ln net.Listener, fs forwardSpec, slots chan struct{}) {
	var delay time.Duration
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			if delay == 0 {
				fmt.Fprintf(os.Stderr, "tuios forward: cannot accept a connection: %v\n", err)
				delay = 5 * time.Millisecond
			} else {
				delay = min(2*delay, time.Second)
			}
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return
			}
			continue
		}
		delay = 0
		if !netutil.PeerIsUs(c) {
			_ = c.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			_ = c.Close()
			continue
		}
		go func() {
			defer func() { <-slots }()
			spliceForward(ctx, c, fs)
		}()
	}
}

func spliceForward(ctx context.Context, c net.Conn, fs forwardSpec) {
	defer c.Close()
	remote, err := fs.dial(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "A connection to port %d on %s failed: %v\n", fs.port, fs.label, fs.explain(err))
		return
	}
	defer remote.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		session.SpliceHalfClose(c, remote)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func forwardDialError(host string, err error) error {
	if _, ok := errors.AsType[*session.HostConnectError](err); ok {
		return explainHostConnectError(host, err)
	}
	return explainHostVerbError(host, "forward", err)
}
