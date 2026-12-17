package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"tuios.dev/ui/examples/gallery/app"
)

//go:embed index.html
var indexHTML string

var page = strings.Replace(indexHTML, "{{CONFIG}}", config(), 1)

func config() string {
	a, _ := json.Marshal(map[string]any{"dark": appearance("dark"), "light": appearance("light")})
	return "(function(){var a=" + string(a) + ";" +
		"var l=window.matchMedia&&matchMedia('(prefers-color-scheme: light)').matches;" +
		"var p=l?a.light:a.dark;" +
		"var w=window.innerWidth||800;if(w<672)p=Object.assign({},p,{fontSize:Math.max(8,Math.floor(w/48))});" +
		"window.__sipConfig={appearance:p};" +
		"try{if(!localStorage.getItem('sip-web-settings'))localStorage.setItem('sip-web-settings',JSON.stringify({transport:'websocket'}))}catch(e){}" +
		"document.documentElement.style.background=p.theme.background;})();"
}

var ansiNames = []string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
	"brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"}

func appearance(theme string) map[string]any {
	bg, fg, ansi := app.Palette(theme)
	t := map[string]string{"background": bg, "foreground": fg, "cursor": fg, "cursorAccent": bg,
		"selectionBackground": mix(bg, fg, 0.3)}
	for i, n := range ansiNames {
		t[n] = ansi[i]
	}
	r, g, b := rgb(bg)
	dr, dg, db := rgb(mix(bg, "#000000", 0.1))
	chrome := map[string]string{
		"--sip-bg": bg, "--webterm-background": bg, "--webterm-scrollbar": ansi[8],
		"--sip-fg": fg, "--sip-border": ansi[0], "--sip-border-strong": ansi[8], "--sip-muted": ansi[15],
		"--sip-accent": ansi[4], "--sip-accent-strong": ansi[12], "--sip-ok": ansi[2], "--sip-warn": ansi[3],
		"--sip-error": ansi[1], "--sip-cursor": fg, "--sip-surface": mix(bg, fg, 0.12),
		"--sip-bg-rgb": fmt.Sprintf("%d, %d, %d", r, g, b), "--sip-bar-bg-rgb": fmt.Sprintf("%d, %d, %d", dr, dg, db),
	}
	return map[string]any{"theme": t, "chrome": chrome, "title": "tuios/ui gallery", "cursorStyle": "bar"}
}

func rgb(hex string) (int, int, int) {
	var r, g, b int
	fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
	return r, g, b
}

func mix(a, b string, frac float64) string {
	r1, g1, b1 := rgb(a)
	r2, g2, b2 := rgb(b)
	f := func(x, y int) int { return min(max(int(float64(x)*(1-frac)+float64(y)*frac+0.5), 0), 255) }
	return fmt.Sprintf("#%02x%02x%02x", f(r1, r2), f(g1, g2), f(b1, b2))
}

func index(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "frame-ancestors 'self'")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("Vary", "User-Agent, Accept")
	fmt.Fprint(w, page)
}

func isBrowser(r *http.Request) bool {
	ua := strings.ToLower(r.UserAgent())
	for _, p := range []string{"curl/", "wget/", "httpie/", "xh/", "powershell", "fetch"} {
		if strings.Contains(ua, p) {
			return false
		}
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}
