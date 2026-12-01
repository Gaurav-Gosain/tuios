package main

import (
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
)

func servePprof() {
	if addr := os.Getenv("GUIOS_PPROF"); addr != "" {
		go func() { log.Println(http.ListenAndServe(addr, nil)) }()
	}
}

var onNewApp func(*App)
