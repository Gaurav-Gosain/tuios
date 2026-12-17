// Command live serves the tuios/ui gallery from a Cloudflare Worker, built
// with marmot. A browser gets a web terminal that runs the gallery over a
// WebSocket. curl gets a tour of the pages as ANSI frames.
package main

import (
	"fmt"
	"net/http"

	"github.com/Gaurav-Gosain/marmot/workers"
)

func main() {
	l, err := workers.Listen("/ws")
	if err != nil {
		panic(err)
	}
	go serveSessions(l)
	http.HandleFunc("/", root)
	http.HandleFunc("/tour", tour)
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok", sessions.Load())
	})
	workers.Serve(nil)
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !isBrowser(r) {
		tour(w, r)
		return
	}
	index(w, r)
}
