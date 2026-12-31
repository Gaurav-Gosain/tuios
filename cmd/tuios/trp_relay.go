package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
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
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

type relayOptions struct {
	listen      string
	url         string
	allowNodes  string
	cert        string
	key         string
	behindProxy bool
	proxyFrom   []string
	stun        string
	logAddrs    bool
	statsEvery  time.Duration
}

func newRelayCommand() *cobra.Command {
	var o relayOptions
	cmd := &cobra.Command{
		Use:   "relay --listen ADDR",
		Short: "Pass TRP packets between machines that cannot reach each other (experimental)",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if o.listen == "" {
				return errors.New("the relay is off by default. Give --listen ADDR, such as --listen :443, to turn it on")
			}
			return runRelay(o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.listen, "listen", "", "Address to listen on, such as :443, or systemd to take the socket of a systemd socket unit")
	f.StringVar(&o.url, "url", "", "Public URL of the relay (default https://HOST:PORT/tuios/relay from --listen)")
	f.StringVar(&o.allowNodes, "allow-nodes", "", "File of the node ids of your machines, one on each line")
	f.StringVar(&o.cert, "cert", "", "TLS certificate file, with --key")
	f.StringVar(&o.key, "key", "", "TLS key file, with --cert")
	f.BoolVar(&o.behindProxy, "behind-proxy", false, "Serve plain HTTP for a reverse proxy that ends TLS")
	f.StringSliceVar(&o.proxyFrom, "proxy-from", nil, "Networks of the proxy, such as 172.18.0.0/16 (default: this machine only)")
	f.StringVar(&o.stun, "stun", "", "UDP address of the STUN server, such as :3478 (off by default)")
	f.BoolVar(&o.logAddrs, "log-addresses", false, "Write the IP addresses of the machines to the log")
	f.DurationVar(&o.statsEvery, "stats-every", time.Minute, "Write the counters to the log at this interval when they change (0 turns it off)")
	cmd.AddCommand(&cobra.Command{
		Use:   "id",
		Short: "Print the node ids of this machine for the allow file of a relay",
		Args:  cobra.NoArgs,
		RunE:  func(_ *cobra.Command, _ []string) error { return printRelayIDs(os.Stdout) },
	})
	return cmd
}

func printRelayIDs(w io.Writer) error {
	name, err := os.Hostname()
	if err != nil {
		name = "this machine"
	}
	client, err := trpclient.RelayKey()
	if err != nil {
		return err
	}
	server, err := trpserver.Key()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s # %s as a client\n", relay.NodeOf(client), name)
	fmt.Fprintf(w, "%s # %s as a server\n", relay.NodeOf(server), name)
	return nil
}

func proxyNets(o relayOptions) ([]netip.Prefix, error) {
	if len(o.proxyFrom) > 0 && !o.behindProxy {
		return nil, errors.New("--proxy-from works only with --behind-proxy")
	}
	nets := make([]netip.Prefix, 0, len(o.proxyFrom))
	for _, s := range o.proxyFrom {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, errfmt.Errorf("%q in --proxy-from is not a network. Write it as 172.18.0.0/16", s)
		}
		nets = append(nets, p.Masked())
	}
	return nets, nil
}

func listenRelay(o relayOptions) (net.Listener, error) {
	ln, err := openRelaySocket(o.listen)
	if err != nil {
		return nil, errfmt.Errorf("cannot listen on %s: %w", o.listen, err)
	}
	if o.behindProxy && len(o.proxyFrom) == 0 && !ln.Addr().(*net.TCPAddr).IP.IsLoopback() {
		_ = ln.Close()
		return nil, errfmt.Errorf("%s is open to other machines, and --behind-proxy serves without TLS. Listen on 127.0.0.1, or name the network of the proxy with --proxy-from", o.listen)
	}
	return ln, nil
}

const (
	listenSystemd   = "systemd"
	systemdSocketFD = 3
)

func openRelaySocket(listen string) (net.Listener, error) {
	if listen != listenSystemd {
		return net.Listen("tcp", listen)
	}
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		return nil, errors.New("systemd gave no socket. Start the relay from a service that has one socket unit")
	}
	f := os.NewFile(systemdSocketFD, listenSystemd)
	defer func() { _ = f.Close() }()
	ln, err := net.FileListener(f)
	if err != nil {
		return nil, err
	}
	if _, ok := ln.Addr().(*net.TCPAddr); !ok {
		_ = ln.Close()
		return nil, errors.New("the socket from systemd is not a TCP socket")
	}
	return ln, nil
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
	nets, err := proxyNets(o)
	if err != nil {
		return err
	}
	ln, err := listenRelay(o)
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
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
		allow.Logf = relayLogf
	} else {
		relayLogf("relay: no machine can use this relay. Name your machines with --allow-nodes FILE")
	}
	cfg := relay.Config{URL: o.url, BehindProxy: o.behindProxy, ProxyNets: nets, LogAddrs: o.logAddrs, Logf: relayLogf}
	if o.stun != "" {
		pc, err := net.ListenPacket("udp", o.stun)
		if err != nil {
			return errfmt.Errorf("cannot listen for STUN on %s: %w", o.stun, err)
		}
		defer func() { _ = pc.Close() }()
		cfg.STUNPort = pc.LocalAddr().(*net.UDPAddr).Port
		go func() { _ = relay.ServeSTUN(pc.(*net.UDPConn)) }()
	}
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(serveLn) }()
	nodes := 0
	if allow != nil {
		nodes = allow.Len()
	}
	if pin != "" {
		fmt.Printf("TRP relay on %s (experimental). URL: %s. Pin: %s. Machines in the allow file: %d\n", ln.Addr(), srv.URL(), pin, nodes)
	} else {
		fmt.Printf("TRP relay on %s behind a proxy (experimental). URL: %s. Machines in the allow file: %d\n", ln.Addr(), srv.URL(), nodes)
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
			sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			srv.Shutdown(sctx, time.Second, time.Minute)
			cancel()
			logStats()
			return nil
		}
	}
}
