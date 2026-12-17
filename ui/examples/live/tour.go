package main

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"sync"
	"time"

	"tuios.dev/ui/examples/gallery/app"
)

const pageTime = 2 * time.Second

//go:embed tour
var drawn embed.FS

type tourKey struct {
	w, h  int
	theme string
}

var (
	tourMu    sync.Mutex
	tourCache = map[tourKey][][]byte{}
	sizesOnce sync.Once
	sizes     []tourKey
)

func prebuilt() []tourKey {
	sizesOnce.Do(func() {
		dirs, _ := fs.Glob(drawn, "tour/*-*x*")
		for _, d := range dirs {
			var k tourKey
			var theme string
			base := path.Base(d)
			for i := range base {
				if base[i] == '-' {
					theme = base[:i]
					if _, err := fmt.Sscanf(base[i+1:], "%dx%d", &k.w, &k.h); err == nil {
						k.theme = theme
						sizes = append(sizes, k)
					}
					break
				}
			}
		}
	})
	return sizes
}

func fit(w, h int, theme string) (tourKey, bool) {
	var best tourKey
	ok := false
	for _, k := range prebuilt() {
		if k.theme == theme && k.w <= w && k.h <= h && k.w*k.h > best.w*best.h {
			best, ok = k, true
		}
	}
	return best, ok
}

func tourPages(k tourKey) [][]byte {
	if b, ok := fit(k.w, k.h, k.theme); ok {
		k = b
	}
	tourMu.Lock()
	defer tourMu.Unlock()
	if p, ok := tourCache[k]; ok {
		return p
	}
	var pages [][]byte
	dir := fmt.Sprintf("tour/%s-%dx%d", k.theme, k.w, k.h)
	if files, _ := fs.Glob(drawn, dir+"/*.ans"); len(files) > 0 {
		for _, f := range files {
			b, _ := drawn.ReadFile(f)
			pages = append(pages, b)
		}
	} else {
		for _, p := range app.Tour(k.w, k.h, k.theme) {
			pages = append(pages, p.ANSI)
		}
	}
	if len(tourCache) >= 16 {
		clear(tourCache)
	}
	tourCache[k] = pages
	return pages
}

func intParam(r *http.Request, name string, def, lo, hi int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return min(max(n, lo), hi)
}

func tour(w http.ResponseWriter, r *http.Request) {
	k := tourKey{w: intParam(r, "cols", 100, 40, 300), h: intParam(r, "rows", 30, 12, 100), theme: "dark"}
	if r.URL.Query().Get("theme") == "light" {
		k.theme = "light"
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	fl, _ := w.(http.Flusher)
	flush := func() {
		if fl != nil {
			fl.Flush()
		}
	}
	pages := tourPages(k)
	fmt.Fprint(w, "\x1b[?25l\x1b[H\x1b[2J")
	for i, p := range pages {
		if i > 0 {
			select {
			case <-r.Context().Done():
				fmt.Fprint(w, "\x1b[0m\x1b[?25h")
				return
			case <-time.After(pageTime):
			}
		}
		fmt.Fprint(w, "\x1b[H")
		w.Write(p)
		flush()
	}
	select {
	case <-r.Context().Done():
	case <-time.After(pageTime):
	}
	fmt.Fprintf(w, "\x1b[0m\x1b[?25h\r\n\r\nTry it live in a browser: https://%s\r\n\r\n", r.Host)
	flush()
}
