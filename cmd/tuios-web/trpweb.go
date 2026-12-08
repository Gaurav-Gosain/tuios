package main

import (
	"context"
	"embed"
	"encoding/hex"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/sip"
	"tuios.dev/trp/wt"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

//go:embed trpweb
var trpWebFiles embed.FS

const trpWebPrefix = "/trp/"

type trpWebInfo struct {
	Running  bool   `json:"running"`
	Port     int    `json:"port,omitempty"`
	CertHash string `json:"cert_hash,omitempty"`
	Message  string `json:"message,omitempty"`
}

type trpWebServer struct {
	ctx  context.Context
	host string

	mu  sync.Mutex
	ln  *wt.Listener
	err error
}

const trpClientTransport = "trp/sip-transport.js"

func installTRPWeb(ctx context.Context, cfg *sip.Config) {
	t := &trpWebServer{ctx: ctx, host: cfg.Host}
	cfg.Routes = append(cfg.Routes, sip.Route{Pattern: trpWebPrefix, Handler: t.handler()})
	cfg.ClientTransport = trpClientTransport
	cfg.PageAPI.Grant = append(cfg.PageAPI.Grant, sip.CapTransport)
}

func (t *trpWebServer) listener() (*wt.Listener, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ln != nil || t.err != nil {
		return t.ln, t.err
	}
	socketPath, err := session.GetSocketPath()
	if err != nil {
		t.err = err
		return nil, err
	}
	ln, err := wt.Listen(net.JoinHostPort(t.host, "0"), wt.Options{})
	if err != nil {
		t.err = err
		return nil, err
	}
	srv, err := trpserver.New(trpserver.Config{Listener: ln, SocketPath: socketPath, Logf: log.Printf})
	if err != nil {
		_ = ln.Close()
		t.err = err
		return nil, err
	}
	go func() { _ = srv.Serve(t.ctx) }()
	log.Printf("TRP over WebTransport for %s on UDP %s (experimental)", trpWebPrefix, ln.Addr())
	t.ln = ln
	return ln, nil
}

func (t *trpWebServer) handler() http.Handler {
	files, _ := fs.Sub(trpWebFiles, "trpweb")
	static := http.StripPrefix(trpWebPrefix, http.FileServerFS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		switch {
		case r.URL.Path == trpWebPrefix+"info":
			t.writeInfo(w)
		case r.URL.Path == trpWebPrefix || strings.HasSuffix(r.URL.Path, ".js") || strings.HasSuffix(r.URL.Path, ".css"):
			static.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func (t *trpWebServer) writeInfo(w http.ResponseWriter) {
	out := trpWebInfo{}
	if webServerConfig.ephemeral {
		out.Message = "The TRP page needs the tuios daemon. Start tuios-web without --ephemeral."
	} else if ln, err := t.listener(); err != nil {
		out.Message = "Cannot start TRP over WebTransport: " + err.Error()
	} else {
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		p, _ := strconv.Atoi(port)
		h := ln.CertHashes()[0]
		out = trpWebInfo{Running: true, Port: p, CertHash: hex.EncodeToString(h[:])}
	}
	data, _ := jsonx.Marshal(out)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}
