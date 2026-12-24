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
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

func newServerCommand() *cobra.Command {
	var listen, authorizedKeys string
	var hold time.Duration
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

When the link to a client drops, the server keeps the session for 24 hours,
so the client can resume it. Set the time with --hold or with
daemon.trp_hold_minutes. A hold of 0 keeps the session until the server stops.
A program on this machine never waits for a client that is cut off.

Run it outside a tuios pane, for example as a service. The daemon treats the
calls of a process in a pane as calls from that pane.`,
		Example: `  # Serve on port 7878
  tuios server --listen :7878

  # Keep a session with no connection for a week
  tuios server --listen :7878 --hold 168h

  # Print the pin of the server key
  tuios server pin`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if listen == "" {
				return errors.New("TRP is off by default. Give --listen ADDR, such as --listen :7878, to turn it on")
			}
			if hold < 0 {
				return errors.New("--hold must be 0 or more, such as --hold 24h. A hold of 0 keeps a session until the server stops")
			}
			h := time.Duration(-1)
			if cmd.Flags().Changed("hold") {
				h = hold
			}
			return runTRPServer(listen, authorizedKeys, h)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "", "Address to listen on, such as :7878")
	cmd.Flags().StringVar(&authorizedKeys, "authorized-keys", "", "File of the SSH keys that may connect (default ~/.ssh/authorized_keys)")
	cmd.Flags().DurationVar(&hold, "hold", 0, "How long to keep a session with no connection, such as 24h. 0 keeps it until the server stops (default daemon.trp_hold_minutes, 24h)")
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

func runTRPServer(listen, authorizedKeys string, hold time.Duration) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	socketPath, err := session.GetSocketPath()
	if err != nil {
		return err
	}
	uc, err := config.LoadUserConfig()
	if err != nil {
		uc = config.DefaultConfig()
	}
	if hold < 0 {
		hold = time.Duration(config.IntValue(uc, "daemon.trp_hold_minutes")) * time.Minute
	}
	if hold == 0 {
		hold = -1
	}
	srv, err := trpserver.New(trpserver.Config{
		Hold:           hold,
		Listen:         listen,
		AuthorizedKeys: authorizedKeys,
		SocketPath:     socketPath,
		Limits: trpserver.Limits{
			MaxSessions:    config.IntValue(uc, "daemon.trp_max_sessions"),
			MaxVerbs:       config.IntValue(uc, "daemon.trp_max_verbs"),
			MaxDaemonConns: config.IntValue(uc, "daemon.trp_max_daemon_conns"),
			MaxAttaches:    config.IntValue(uc, "daemon.trp_max_attaches"),
			AttachMemory:   config.IntValue(uc, "daemon.trp_attach_memory_mb") << 20,
		},
		Logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05 ")+format+"\n", args...)
		},
	})
	if err != nil {
		return errfmt.Errorf("cannot start the TRP server on %s: %w", listen, err)
	}
	removeInfo, err := trpinfo.WriteInfo(srv.Info())
	if err != nil {
		return err
	}
	defer removeInfo()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Printf("TRP server on %s (experimental). Pin: %s. Node: %s\n", srv.Addr(), srv.Pin(), srv.Node())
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
	stateSync bool
	predict   string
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

TARGET can also be tuios://NODE/SESSION. NODE is the node id of the server:
52 characters that name its key. The client keeps the node id of each
server that it connects to, in known_nodes, with the last address that
worked. A node id URI then goes to that address. It has no port.

The client checks the key of the server against a pin that it keeps. To get
the pin the first time, give the name of a host in the [hosts] table:
'tuios connect build' asks the daemon of build for the pin over the SSH link
of the host, keeps it, and connects. Or give the pin with --pin, or in the
URI as ?pin=SHA256:.... When the key of the server changes, the client
refuses to connect: check the new key with 'tuios server pin' on the server,
then run 'tuios connect --forget ADDR'.

The client proves an SSH key from ssh-agent or ~/.ssh. Its public key must be
in ~/.ssh/authorized_keys on the server.

After a lost connection, the client connects again and the session goes on.
Pane output that came while the link was down is sent then.

On a slow link, a pane that falls behind shows its newest screen in place of
every byte of its output. Typed text shows before the server echoes it, with
an underline until the echo comes. Use --state-sync=false and --predict off
to turn these off.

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

  # Or give the pin in the URI
  tuios connect 'tuios://buildbox:7878/work?pin=SHA256:...'

  # Send one verb and print its result
  tuios connect tuios://buildbox --call list-sessions

  # Send every byte of output and show only what the server echoes
  tuios connect --state-sync=false --predict off tuios://buildbox/work

  # Connect by the node id of a server that you reached before
  tuios connect tuios://NODE/work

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
	f.BoolVar(&o.forget, "forget", false, "Forget the pin and the node kept for TARGET (HOST:PORT or tuios://NODE) and stop")
	f.StringVar(&o.verb, "call", "", "Send this verb, print its result as JSON and stop, in place of an attach")
	f.StringVar(&o.params, "params", "", "Params of the --call verb, as a JSON object")
	f.IntVar(&o.count, "count", 0, "With --call subscribe: stop after this many events (default: run until Ctrl+C)")
	f.StringVar(&o.logPath, "log", "", "Append a line to this file for each lost and each new connection")
	f.BoolVar(&o.stateSync, "state-sync", true, "Show the newest screen of a pane that falls behind, in place of every byte of its output. --state-sync=false turns it off")
	f.StringVar(&o.predict, "predict", "on", "Show typed text before the server echoes it, underlined until it does: off, on (when the round trip is over 30 ms), or always")
	f.StringVar(&o.tokenFile, "token-file", "", "Read an agent token from this file and give it in place of an SSH key (or set TUIOS_TRP_TOKEN)")
	f.IntVar(&o.forward, "forward", 0, "Reach this TCP port on the loopback of the server from this machine, in place of an attach")
	f.IntVar(&o.local, "local", -1, "With --forward: the port to listen on here, 0 for any free port (default: the same port when it is free)")
	f.StringVar(&o.addrFile, "addr-file", "", "With --forward: also write the local address to this file once the forward listens")
	registerInterfaceFlags(cmd)
	return cmd
}

func runConnect(arg string, o connectOptions) error {
	if o.forget {
		return forgetTarget(arg)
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
	predict, err := trpclient.ParsePredict(o.predict)
	if err != nil {
		return err
	}
	tok, err := agentToken(o.tokenFile)
	if err != nil {
		return err
	}
	client, err := trpclient.Dial(ctx, trpclient.Options{Addr: target.Addr(), Pin: pin, Build: version, Logf: logf, StateSync: o.stateSync, Predict: predict, Token: tok})
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	defer closeOnHangup(client)()
	if save {
		if err := trpclient.SavePin(target.Addr(), pin); err != nil {
			return err
		}
	}
	if err := keepNode(client, target.Addr()); err != nil {
		return err
	}
	if o.forward != 0 {
		return explainLinkKey(target.Addr(), connectForward(client, "tuios://"+target.Addr(), o))
	}
	if o.verb != "" {
		var params json.RawMessage
		if o.params != "" {
			params = json.RawMessage(o.params)
		}
		if o.verb == "subscribe" {
			return explainLinkKey(target.Addr(), streamTRPEvents(client, params, o.count))
		}
		raw, err := client.CallWithTimeout(o.verb, params, 30*time.Second)
		if err != nil {
			return explainLinkKey(target.Addr(), err)
		}
		fmt.Println(string(raw))
		return nil
	}
	if _, err := client.CallWithTimeout("list-sessions", nil, 10*time.Second); err != nil && linkKeyRefused(err) {
		return explainLinkKey(target.Addr(), err)
	}
	name := "tuios://" + target.Addr()
	session.SetRemoteDaemon(&session.RemoteDaemon{
		Name:   name,
		Attach: client.Attach,
		Verb:   func() (net.Conn, error) { return client.VerbConn(), nil },
		Daemon: func() (net.Conn, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return client.Open(ctx, daemonclient.OpenOptions{})
		},
	})
	defer session.SetRemoteDaemon(nil)
	connectedRemote = name
	return runDaemonSessionOn("", target.Session, target.Session != "")
}

func linkKeyRefused(err error) bool {
	return strings.Contains(err.Error(), "this key may open host link streams only")
}

func explainLinkKey(addr string, err error) error {
	if err == nil || !linkKeyRefused(err) {
		return err
	}
	return errfmt.Errorf("the server at %s takes this SSH key for a host link only, because tuios paired it. Add the machine to [hosts] in the config on this machine. Then run 'tuios attach --host NAME'. For tuios connect, add another key to ~/.ssh/authorized_keys on the server", addr)
}

func closeOnHangup(client *trpclient.Client) func() {
	hup := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		select {
		case <-hup:
			_ = client.Close()
			os.Exit(signalExitCode(syscall.SIGHUP))
		case <-done:
		}
	}()
	return func() {
		signal.Stop(hup)
		close(done)
	}
}

func keepNode(client *trpclient.Client, addr string) error {
	n := client.Node()
	if n.IsZero() {
		return nil
	}
	return trpclient.SaveNode(trpclient.KnownNode{Node: n, Addr: addr})
}

func forgetTarget(arg string) error {
	var addr string
	if trpclient.IsURI(arg) {
		t, err := trpclient.ParseURI(arg)
		if err != nil {
			return err
		}
		if !t.Node.IsZero() {
			k, ok, err := trpclient.LookupNode(t.Node)
			if err != nil {
				return err
			}
			if !ok {
				return errfmt.Errorf("no node %s is kept", t.Node)
			}
			if _, err := trpclient.ForgetNode(t.Node); err != nil {
				return err
			}
			fmt.Printf("Forgot the node %s.\n", t.Node)
			if k.Addr == "" {
				return nil
			}
			if _, err := trpclient.ForgetPin(k.Addr); err != nil {
				return err
			}
			fmt.Printf("Forgot the pin of %s.\n", k.Addr)
			return nil
		}
		addr = t.Addr()
	} else {
		addr = arg
		if !strings.Contains(addr, ":") {
			addr = net.JoinHostPort(addr, strconv.Itoa(trpclient.DefaultPort))
		}
	}
	ok, err := trpclient.ForgetPin(addr)
	if err != nil {
		return err
	}
	gone, err := trpclient.ForgetNodesAt(addr)
	if err != nil {
		return err
	}
	if !ok && len(gone) == 0 {
		return errfmt.Errorf("no pin is kept for %s", addr)
	}
	if ok {
		fmt.Printf("Forgot the pin of %s.\n", addr)
	}
	for _, n := range gone {
		fmt.Printf("Forgot the node %s.\n", n)
	}
	return nil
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
		if !t.Node.IsZero() {
			if o.pin != "" || !t.Pin.IsZero() {
				return t, transport.Pin{}, false, errors.New("a node id names the key of the server. Do not give --pin with it")
			}
			pin, err := trpclient.ResolveNode(&t)
			return t, pin, false, err
		}
		if o.pin != "" {
			pin, err := transport.ParsePin(o.pin)
			if err == nil && !t.Pin.IsZero() && pin != t.Pin {
				err = errfmt.Errorf("the pin %s of --pin does not match the pin %s of the URI", pin, t.Pin)
			}
			if err == nil {
				err = trpclient.CheckPin(t.Addr(), pin)
			}
			return t, pin, err == nil, err
		}
		if !t.Pin.IsZero() {
			if err := trpclient.CheckPin(t.Addr(), t.Pin); err != nil {
				return t, t.Pin, false, err
			}
			return t, t.Pin, true, nil
		}
		pin, err := pinFor(t.Addr())
		return t, pin, false, err
	}
	if hc, ok := hostConfig(arg); ok && hc.Transport == federation.TransportTRP {
		return trpHostTarget(arg, hc, o)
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
	hc, inTable := hostConfig(host)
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
	if o.addr == "" && (!inTable || hc.Addr == "") {
		return t, pin, errfmt.Errorf("%s is not in the [hosts] table. Give the server with --addr HOST[:PORT]", host)
	}
	addr := pinAddr(hc, o.addr, res.Port)
	if o.addr == "" && hc.TRPAddr == "" && res.Port != trpclient.DefaultPort {
		fmt.Printf("The TRP server of %s listens on port %d. Set trp_addr = %q in [hosts.%s] before you set transport = \"trp\".\n", host, res.Port, addr, host)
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

func trpHostTarget(host string, hc config.HostConfig, o connectOptions) (trpclient.Target, transport.Pin, bool, error) {
	var t trpclient.Target
	addr := pinAddr(hc, o.addr, trpclient.DefaultPort)
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		h, p = strings.Trim(addr, "[]"), strconv.Itoa(trpclient.DefaultPort)
	}
	t.Host = h
	t.Port, _ = strconv.Atoi(p)
	if o.pin != "" {
		pin, err := transport.ParsePin(o.pin)
		return t, pin, err == nil, err
	}
	pin, ok, err := trpclient.LookupPin(t.Addr())
	if err != nil {
		return t, pin, false, err
	}
	if !ok {
		return t, pin, false, errfmt.Errorf("no TRP pin is kept for %s, and %s links over TRP, so it cannot give the pin. Give it with --pin (run 'tuios server pin' on %s), or set transport = \"ssh\" for %s, run 'tuios connect %s', then set transport = \"trp\" again", t.Addr(), host, host, host, host)
	}
	return t, pin, false, nil
}

func pinAddr(hc config.HostConfig, given string, port int) string {
	switch {
	case given != "":
		return given
	case hc.TRPAddr != "":
		return trpclient.LinkAddr(federation.Host{Addr: hc.Addr, TRPAddr: hc.TRPAddr})
	}
	return net.JoinHostPort(trpclient.LinkMachine(hc.Addr), strconv.Itoa(port))
}

func hostConfig(host string) (config.HostConfig, bool) {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return config.HostConfig{}, false
	}
	h, ok := cfg.Hosts[host]
	return h, ok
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
	pin := t.Pin
	switch {
	case !t.Node.IsZero() && !pin.IsZero():
		return errors.New("a node id names the key of the server. Do not give a pin with it")
	case !t.Node.IsZero():
		pin, err = trpclient.ResolveNode(&t)
	case pin.IsZero():
		pin, err = pinFor(t.Addr())
	default:
		err = trpclient.CheckPin(t.Addr(), pin)
	}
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
	var tr trpclient.Transfer
	if up {
		tr, err = client.Put(ctx, src, t.Path, nil)
	} else {
		tr, err = client.Get(ctx, t.Path, dst, nil)
	}
	if err != nil {
		return explainLinkKey(t.Addr(), err)
	}
	fmt.Print(copyReport(tr, time.Since(start), client.Kind()))
	if !up && tr.Path != "" {
		fmt.Printf("The copy is at %s.\n", tr.Path)
	}
	return nil
}

func copyReport(tr trpclient.Transfer, took time.Duration, kind string) string {
	var b strings.Builder
	if tr.Restarted {
		b.WriteString("The kept bytes of a cut copy did not match the file, so the copy started again at byte 0.\n")
	}
	if tr.Held() {
		fmt.Fprintf(&b, "The target has the same %d bytes (sha256). Nothing to copy.\n", tr.Size)
		return b.String()
	}
	sent := tr.Size - tr.Offset
	switch tr.Lost {
	case 0:
	case 1:
		b.WriteString("The link went down 1 time. The copy continued on a new connection.\n")
	default:
		fmt.Fprintf(&b, "The link went down %d times. The copy continued on a new connection.\n", tr.Lost)
	}
	if tr.Offset > 0 {
		fmt.Fprintf(&b, "Resumed at byte %d of %d.\n", tr.Offset, tr.Size)
	}
	fmt.Fprintf(&b, "Copied %d bytes in %s (%.1f MB/s) over %s.\n", sent, took.Round(time.Millisecond), float64(sent)/took.Seconds()/1e6, kind)
	return b.String()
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
