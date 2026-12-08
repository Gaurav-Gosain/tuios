package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
)

type relayOptions struct {
	listen      string
	url         string
	allowNodes  string
	cert        string
	key         string
	behindProxy bool
	statsEvery  time.Duration
}

func newRelayCommand() *cobra.Command {
	var o relayOptions
	cmd := &cobra.Command{
		Use:   "relay --listen ADDR",
		Short: "Pass TRP packets between machines that cannot reach each other (experimental)",
		Long: `Run a TRP relay. A relay passes TRP packets between a client and a
tuios server that the client cannot reach directly, for example a server
behind a NAT.

The relay is experimental and off by default. It runs only while this
command runs. The tuios project runs no relay. You run your own.

A server homes on the relay with its node id. Only the node ids in the file
that --allow-nodes names can home. Put one node id on each line. 'tuios
server --listen' prints the node id of a server. A client can send to a
homed server only with a ticket that the server signed for it.

The relay cannot read or change the packets. It sees node ids, addresses,
packet sizes and times.

The relay uses TLS on TCP. Without --cert and --key, it makes a key in the
state folder of tuios and prints its pin. Clients then check the relay key
with that pin.`,
		Example: `  # Serve on port 443 with a key of its own
  tuios relay --listen :443 --url https://relay.example.net/tuios/relay --allow-nodes ~/relay-nodes

  # Serve behind a reverse proxy that ends TLS
  tuios relay --listen 127.0.0.1:8080 --behind-proxy --url https://relay.example.net/tuios/relay --allow-nodes ~/relay-nodes`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if o.listen == "" {
				return errors.New("the relay is off by default. Give --listen ADDR, such as --listen :443, to turn it on")
			}
			return runRelay(o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.listen, "listen", "", "Address to listen on, such as :443")
	f.StringVar(&o.url, "url", "", "Public URL of the relay (default https://HOST:PORT/tuios/relay from --listen)")
	f.StringVar(&o.allowNodes, "allow-nodes", "", "File of the node ids that can home on the relay, one on each line")
	f.StringVar(&o.cert, "cert", "", "TLS certificate file, with --key")
	f.StringVar(&o.key, "key", "", "TLS key file, with --cert")
	f.BoolVar(&o.behindProxy, "behind-proxy", false, "Serve plain HTTP for a reverse proxy that ends TLS")
	f.DurationVar(&o.statsEvery, "stats-every", time.Minute, "Write the counters to the log at this interval when they change (0 turns it off)")
	return cmd
}

func relayLogf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, time.Now().Format("15:04:05 ")+format+"\n", args...)
}

func relayTLS(o relayOptions) (tls.Certificate, string, error) {
	if (o.cert == "") != (o.key == "") {
		return tls.Certificate{}, "", errors.New("give --cert and --key together")
	}
	if o.cert != "" {
		cert, err := tls.LoadX509KeyPair(o.cert, o.key)
		if err != nil {
			return cert, "", errfmt.Errorf("cannot read the TLS key pair: %w", err)
		}
		return cert, transport.PinOf(cert.Leaf.RawSubjectPublicKeyInfo).String(), nil
	}
	seed, err := trpinfo.Secret("relay_key", ed25519.SeedSize)
	if err != nil {
		return tls.Certificate{}, "", errfmt.Errorf("cannot read the relay key: %w", err)
	}
	id, err := transport.NewIdentity(ed25519.NewKeyFromSeed(seed))
	if err != nil {
		return tls.Certificate{}, "", err
	}
	return id.TLSCertificate(), id.Pin().String(), nil
}

func runRelay(o relayOptions) error {
	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return errfmt.Errorf("cannot listen on %s: %w", o.listen, err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if o.url == "" {
		if o.behindProxy {
			return errors.New("give --url with --behind-proxy: the URL is the public URL of the proxy")
		}
		host, _, _ := net.SplitHostPort(o.listen)
		if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
			host = "localhost"
		}
		o.url = "https://" + net.JoinHostPort(host, strconv.Itoa(port)) + relay.DefaultPath
	}
	var allow *relay.AllowList
	if o.allowNodes != "" {
		if allow, err = relay.LoadAllowList(o.allowNodes); err != nil {
			return errfmt.Errorf("cannot read the allow file %s: %w", o.allowNodes, err)
		}
	} else {
		relayLogf("relay: no node can home here. Give --allow-nodes FILE to let servers home")
	}
	cfg := relay.Config{URL: o.url, BehindProxy: o.behindProxy, Logf: relayLogf}
	if allow != nil {
		cfg.Allow = allow.Allowed
	}
	srv, err := relay.NewServer(cfg)
	if err != nil {
		return err
	}
	pin := ""
	serveLn := ln
	if !o.behindProxy {
		cert, p, err := relayTLS(o)
		if err != nil {
			return err
		}
		pin = p
		serveLn = tls.NewListener(ln, &tls.Config{
			Certificates: []tls.Certificate{cert},
			NextProtos:   []string{"http/1.1"},
			MinVersion:   tls.VersionTLS13,
		})
	}
	if err := trpinfo.WriteRelayInfo(trpinfo.RelayInfo{URL: srv.URL(), Pin: pin, Addr: ln.Addr().String(), Port: port, PID: os.Getpid()}); err != nil {
		return err
	}
	defer trpinfo.RemoveRelayInfo()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(serveLn) }()
	nodes := 0
	if allow != nil {
		nodes = allow.Len()
	}
	if pin != "" {
		fmt.Printf("TRP relay on %s (experimental). URL: %s. Pin: %s. Nodes that can home: %d\n", ln.Addr(), srv.URL(), pin, nodes)
	} else {
		fmt.Printf("TRP relay on %s behind a proxy (experimental). URL: %s. Nodes that can home: %d\n", ln.Addr(), srv.URL(), nodes)
	}

	logStats := func() {
		b, _ := jsonx.Marshal(srv.Stats())
		relayLogf("relay: stats %s", b)
	}
	var tick <-chan time.Time
	if o.statsEvery > 0 {
		t := time.NewTicker(o.statsEvery)
		defer t.Stop()
		tick = t.C
	}
	var last relay.Stats
	for {
		select {
		case err := <-served:
			logStats()
			return err
		case <-tick:
			if st := srv.Stats(); st != last {
				last = st
				logStats()
			}
		case <-ctx.Done():
			relayLogf("relay: stopping. The peers get a notice to connect again")
			srv.Restart(time.Second, time.Minute)
			_ = srv.Close()
			for end := time.Now().Add(2 * time.Second); srv.Stats().Conns > 0 && time.Now().Before(end); {
				time.Sleep(20 * time.Millisecond)
			}
			logStats()
			return nil
		}
	}
}
