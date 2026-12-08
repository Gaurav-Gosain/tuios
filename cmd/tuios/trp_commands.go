package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	trpsession "tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

func newServerCommand() *cobra.Command {
	var listen, authorizedKeys string
	cmd := &cobra.Command{
		Use:   "server --listen ADDR",
		Short: "Serve this machine's daemon over TRP (experimental)",
		Long: `Serve this machine's tuios daemon over TRP, the tuios remote protocol.

TRP is experimental and off by default. It runs only while this command runs.
A client connects with 'tuios connect tuios://HOST[:PORT]/SESSION'.

TRP runs over QUIC on UDP, and over TLS on TCP when UDP is blocked, on the
same port. The server proves its key with a pin, the SHA-256 of its public
key. A client proves an SSH key of the user: the server accepts the keys in
~/.ssh/authorized_keys, or in the file --authorized-keys names. The server
key is made on the first run and kept in the state folder of tuios.

Run it outside a tuios pane, for example as a service. The daemon treats the
calls of a process in a pane as calls from that pane.`,
		Example: `  # Serve on port 7878
  tuios server --listen :7878

  # Print the pin of the server key
  tuios server pin`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if listen == "" {
				return errors.New("TRP is off by default. Give --listen ADDR, such as --listen :7878, to turn it on")
			}
			return runTRPServer(listen, authorizedKeys)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "", "Address to listen on, such as :7878")
	cmd.Flags().StringVar(&authorizedKeys, "authorized-keys", "", "File of the SSH keys that may connect (default ~/.ssh/authorized_keys)")
	cmd.AddCommand(newServerTokenCommand())
	cmd.AddCommand(&cobra.Command{
		Use:   "pin",
		Short: "Print the pin of the TRP server key",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if in, err := trpinfo.ReadInfo(); err == nil {
				fmt.Println(in.Pin)
				return nil
			}
			return errors.New("no TRP server runs on this machine. Start one with 'tuios server --listen :PORT'")
		},
	})
	return cmd
}

func runTRPServer(listen, authorizedKeys string) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	socketPath, err := session.GetSocketPath()
	if err != nil {
		return err
	}
	srv, err := trpserver.New(trpserver.Config{
		Listen:         listen,
		AuthorizedKeys: authorizedKeys,
		SocketPath:     socketPath,
		Logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05 ")+format+"\n", args...)
		},
	})
	if err != nil {
		return errfmt.Errorf("cannot start the TRP server on %s: %w", listen, err)
	}
	if err := trpinfo.WriteInfo(srv.Info()); err != nil {
		return err
	}
	defer trpinfo.RemoveInfo()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Printf("TRP server on %s (experimental). Pin: %s\n", srv.Addr(), srv.Pin())
	return srv.Serve(ctx)
}

type connectOptions struct {
	pin       string
	addr      string
	session   string
	forget    bool
	verb      string
	params    string
	count     int
	logPath   string
	tokenFile string
	forward   int
	local     int
	addrFile  string
}

func newConnectCommand() *cobra.Command {
	var o connectOptions
	cmd := &cobra.Command{
		Use:   "connect TARGET",
		Short: "Attach to a daemon on another machine over TRP (experimental)",
		Long: `Attach to the tuios daemon of another machine over TRP, the tuios remote
protocol. TRP is experimental. The host links of tuios stay on SSH.

TARGET is tuios://HOST[:PORT]/SESSION, or the name of a host in the [hosts]
table. The port is 7878 when the URI names none. Without a session, the most
recent session of the host is attached. A session that does not exist is
made.

The client checks the key of the server against a pin that it keeps. To get
the pin the first time, give the name of a host in the [hosts] table:
'tuios connect build' asks the daemon of build for the pin over the SSH link
of the host, keeps it, and connects. Or give the pin with --pin. When the key
of the server changes, the client refuses to connect: check the new key with
'tuios server pin' on the server, then run 'tuios connect --forget ADDR'.

The client proves an SSH key from ssh-agent or ~/.ssh. Its public key must be
in ~/.ssh/authorized_keys on the server.

After a lost connection, the client connects again and the session goes on.
Pane output that came while the link was down is sent then.

With --forward PORT, the client attaches to nothing. It listens on 127.0.0.1
here, as 'tuios forward' does, and each connection to it reaches PORT on the
loopback of the server over TRP. The first line on stdout is the local
address. The forward runs until you stop it with Ctrl+C.`,
		Example: `  # The first time: get the pin over the SSH link of build
  tuios connect build

  # Later, straight over TRP
  tuios connect tuios://buildbox/work

  # Give the pin by hand
  tuios connect --pin SHA256:... tuios://buildbox:7878/work

  # Send one verb and print its result
  tuios connect tuios://buildbox --call list-sessions

  # Reach port 8080 on the loopback of the server
  tuios connect tuios://buildbox --forward 8080`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runConnect(args[0], o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.pin, "pin", "", "Pin of the server key, SHA256:..., for the first contact")
	f.StringVar(&o.addr, "addr", "", "HOST[:PORT] of the TRP server of a host, when its [hosts] address is an ssh_config alias")
	f.StringVarP(&o.session, "session", "s", "", "Session to attach, in place of the one in TARGET")
	f.BoolVar(&o.forget, "forget", false, "Forget the pin kept for TARGET (HOST:PORT) and stop")
	f.StringVar(&o.verb, "call", "", "Send this verb, print its result as JSON and stop, in place of an attach")
	f.StringVar(&o.params, "params", "", "Params of the --call verb, as a JSON object")
	f.IntVar(&o.count, "count", 0, "With --call subscribe: stop after this many events (default: run until Ctrl+C)")
	f.StringVar(&o.logPath, "log", "", "Append a line to this file for each lost and each new connection")
	f.StringVar(&o.tokenFile, "token-file", "", "Read an agent token from this file and give it in place of an SSH key (or set TUIOS_TRP_TOKEN)")
	f.IntVar(&o.forward, "forward", 0, "Reach this TCP port on the loopback of the server from this machine, in place of an attach")
	f.IntVar(&o.local, "local", -1, "With --forward: the port to listen on here, 0 for any free port (default: the same port when it is free)")
	f.StringVar(&o.addrFile, "addr-file", "", "With --forward: also write the local address to this file once the forward listens")
	registerInterfaceFlags(cmd)
	return cmd
}

func runConnect(arg string, o connectOptions) error {
	if o.forget {
		addr := strings.TrimPrefix(strings.TrimSuffix(arg, "/"), "tuios://")
		if !strings.Contains(addr, ":") {
			addr = net.JoinHostPort(addr, strconv.Itoa(trpclient.DefaultPort))
		}
		ok, err := trpclient.ForgetPin(addr)
		if err != nil {
			return err
		}
		if !ok {
			return errfmt.Errorf("no pin is kept for %s", addr)
		}
		fmt.Printf("Forgot the pin of %s.\n", addr)
		return nil
	}
	target, pin, save, err := connectTarget(arg, o)
	if err != nil {
		return err
	}
	if o.session != "" {
		target.Session = o.session
	}
	logf := clientLogf
	if o.logPath != "" {
		fh, err := os.OpenFile(o.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer func() { _ = fh.Close() }()
		logf = func(format string, args ...any) {
			fmt.Fprintf(fh, time.Now().Format("15:04:05.000 ")+format+"\n", args...)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tok, err := agentToken(o.tokenFile)
	if err != nil {
		return err
	}
	client, err := trpclient.Dial(ctx, trpclient.Options{Addr: target.Addr(), Pin: pin, Build: version, Logf: logf, Token: tok})
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if save {
		if err := trpclient.SavePin(target.Addr(), pin); err != nil {
			return err
		}
	}
	if o.forward != 0 {
		return connectForward(client, "tuios://"+target.Addr(), o)
	}
	if o.verb != "" {
		var params json.RawMessage
		if o.params != "" {
			params = json.RawMessage(o.params)
		}
		if o.verb == "subscribe" {
			return streamTRPEvents(client, params, o.count)
		}
		raw, err := client.CallWithTimeout(o.verb, params, 30*time.Second)
		if err != nil {
			return err
		}
		fmt.Println(string(raw))
		return nil
	}
	name := "tuios://" + target.Addr()
	session.SetRemoteDaemon(&session.RemoteDaemon{
		Name:   name,
		Attach: client.Attach,
		Verb:   func() (net.Conn, error) { return client.VerbConn(), nil },
	})
	defer session.SetRemoteDaemon(nil)
	connectedRemote = name
	return runDaemonSessionOn("", target.Session, target.Session != "")
}

func streamTRPEvents(client *trpclient.Client, params json.RawMessage, count int) error {
	ev, err := client.Subscribe(params)
	if err != nil {
		return err
	}
	defer func() { _ = ev.Close() }()
	fmt.Println(string(ev.Result))
	for n := 0; count <= 0 || n < count; n++ {
		line, err := ev.Next()
		if err != nil {
			return err
		}
		fmt.Println(string(line))
	}
	return nil
}

func agentToken(path string) ([]byte, error) {
	if path == "" {
		return []byte(strings.TrimSpace(os.Getenv("TUIOS_TRP_TOKEN"))), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errfmt.Errorf("cannot read the agent token: %w", err)
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return nil, errfmt.Errorf("%s holds no agent token", path)
	}
	return []byte(tok), nil
}

func connectTarget(arg string, o connectOptions) (trpclient.Target, transport.Pin, bool, error) {
	if trpclient.IsURI(arg) {
		t, err := trpclient.ParseURI(arg)
		if err != nil {
			return t, transport.Pin{}, false, err
		}
		if o.pin != "" {
			pin, err := transport.ParsePin(o.pin)
			return t, pin, err == nil, err
		}
		pin, err := pinFor(t.Addr())
		return t, pin, false, err
	}
	t, pin, err := bootstrapPin(arg, o)
	return t, pin, false, err
}

func pinFor(addr string) (transport.Pin, error) {
	pin, ok, err := trpclient.LookupPin(addr)
	if err != nil {
		return pin, err
	}
	if !ok {
		return pin, errfmt.Errorf("no pin is kept for %s. Get it over the SSH link with 'tuios connect HOST' for a host in the [hosts] table, or give it with --pin (run 'tuios server pin' on the server)", addr)
	}
	return pin, nil
}

func bootstrapPin(host string, o connectOptions) (trpclient.Target, transport.Pin, error) {
	var t trpclient.Target
	if err := ensureDaemon(); err != nil {
		return t, transport.Pin{}, err
	}
	vc, _, err := session.DialVerbClientThroughHost(host, version)
	if err != nil {
		return t, transport.Pin{}, explainHostConnectError(host, err)
	}
	defer func() { _ = vc.Close() }()
	raw, err := vc.Call("trp-pin", nil)
	if err != nil {
		return t, transport.Pin{}, errfmt.Errorf("tuios on %s did not give the pin of its TRP server: %w", host, err)
	}
	var res struct {
		Running bool   `json:"running"`
		Pin     string `json:"pin"`
		Port    int    `json:"port"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return t, transport.Pin{}, err
	}
	if !res.Running {
		return t, transport.Pin{}, errfmt.Errorf("no TRP server runs on %s. Start one there with 'tuios server --listen :PORT'", host)
	}
	pin, err := transport.ParsePin(res.Pin)
	if err != nil {
		return t, pin, err
	}
	addr := o.addr
	if addr == "" {
		addr, err = hostAddress(host)
		if err != nil {
			return t, pin, err
		}
	}
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		h, p = addr, strconv.Itoa(res.Port)
	}
	t.Host = h
	t.Port, _ = strconv.Atoi(p)
	if o.pin != "" && o.pin != pin.String() {
		return t, pin, errfmt.Errorf("the pin %s does not match the pin %s that %s gave over its SSH link", o.pin, pin, host)
	}
	if err := trpclient.SavePin(t.Addr(), pin); err != nil {
		return t, pin, err
	}
	fmt.Printf("Kept the pin of %s for %s: %s\n", host, t.Addr(), pin)
	return t, pin, nil
}

func hostAddress(host string) (string, error) {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return "", err
	}
	h, ok := cfg.Hosts[host]
	if !ok || h.Addr == "" {
		return "", errfmt.Errorf("%s is not in the [hosts] table. Give the server with --addr HOST[:PORT]", host)
	}
	addr := h.Addr
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		addr = addr[i+1:]
	}
	return addr, nil
}

var connectedRemote string

func isTRPCopy(args []string) bool {
	for _, a := range args {
		if trpclient.IsURI(a) {
			return true
		}
	}
	return false
}

func runTRPCopy(args []string) error {
	if len(args) != 2 {
		return errors.New("a copy over TRP takes one SRC and one DST, one of them a tuios://HOST/PATH")
	}
	src, dst := args[0], args[1]
	up := trpclient.IsURI(dst)
	if up == trpclient.IsURI(src) {
		return errors.New("a copy over TRP has one side on this machine and one tuios://HOST/PATH")
	}
	remote := src
	if up {
		remote = dst
	}
	t, err := trpclient.ParseURI(remote)
	if err != nil {
		return err
	}
	pin, err := pinFor(t.Addr())
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tok, err := agentToken("")
	if err != nil {
		return err
	}
	client, err := trpclient.Dial(ctx, trpclient.Options{Addr: t.Addr(), Pin: pin, Build: version, Token: tok})
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	start := time.Now()
	var size int64
	progress := func(done, total int64) { size = total }
	if up {
		err = client.Put(ctx, src, t.Path, progress)
	} else {
		_, err = client.Get(ctx, t.Path, dst, progress)
	}
	if err != nil {
		return err
	}
	took := time.Since(start)
	fmt.Printf("Copied %d bytes in %s (%.1f MB/s) over %s.\n", size, took.Round(time.Millisecond), float64(size)/took.Seconds()/1e6, client.Kind())
	return nil
}

func connectForward(client *trpclient.Client, label string, o connectOptions) error {
	if o.forward < 1 || o.forward > 65535 {
		return errfmt.Errorf("the port of --forward must be a number from 1 to 65535, not %d", o.forward)
	}
	port := uint16(o.forward)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	probe, err := client.Forward(ctx, port)
	cancel()
	if err != nil {
		return explainTRPForward(label, err)
	}
	_ = probe.Close()
	return serveForward(os.Stdout, forwardSpec{
		label: label, port: o.forward, local: o.local, addrFile: o.addrFile,
		dial: func(ctx context.Context) (io.ReadWriteCloser, error) {
			return client.Forward(ctx, port)
		},
		explain: func(err error) error { return explainTRPForward(label, err) },
	})
}

func explainTRPForward(label string, err error) error {
	if fe, ok := errors.AsType[*trpsession.ForwardError](err); ok {
		return errfmt.Errorf("%s refused the forward: %s", label, fe.Message)
	}
	return err
}
