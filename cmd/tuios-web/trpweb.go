package main

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"

	"github.com/Gaurav-Gosain/sip"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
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

func installTRPWeb(cfg *sip.Config) {
	cfg.Routes = append(cfg.Routes, sip.Route{Pattern: trpWebPrefix, Handler: trpWebHandler(trpinfo.ReadInfo)})
}

func trpWebHandler(read func() (trpinfo.Info, error)) http.Handler {
	files, _ := fs.Sub(trpWebFiles, "trpweb")
	static := http.StripPrefix(trpWebPrefix, http.FileServerFS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		switch {
		case r.URL.Path == trpWebPrefix+"info":
			writeTRPWebInfo(w, read)
		case r.URL.Path == trpWebPrefix || strings.HasSuffix(r.URL.Path, ".js") || strings.HasSuffix(r.URL.Path, ".css"):
			static.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func writeTRPWebInfo(w http.ResponseWriter, read func() (trpinfo.Info, error)) {
	in, err := read()
	out := trpWebInfo{}
	switch {
	case err != nil:
		out.Message = "No TRP server runs on this machine. Start one with: tuios server --listen :7878"
	case len(in.WebTransport) == 0:
		out.Message = "The TRP server on this machine has no WebTransport endpoint. Update tuios and start the server again."
	default:
		out = trpWebInfo{Running: true, Port: in.Port, CertHash: in.WebTransport[0]}
	}
	data, _ := jsonx.Marshal(out)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}
