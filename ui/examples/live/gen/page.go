package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"tuios.dev/tml"
	"tuios.dev/ui/examples/gallery/app"
)

//go:embed index.html
var indexHTML string

//go:embed play.html
var playHTML string

func page() string { return strings.Replace(indexHTML, "{{CONFIG}}", config("tuios/ui gallery", ""), 1) }

// playPage is the playground page. examples are the documents of the
// Examples menu, and the catalog gives the editor its completions.
func playPage(examples []example) string {
	ex, _ := json.Marshal(examples)
	return strings.NewReplacer(
		"{{CONFIG}}", config("tuios/ui playground", "tml-play-theme"),
		"{{EXAMPLES}}", string(ex),
		"{{CATALOG}}", catalog(),
	).Replace(playHTML)
}

type example struct {
	Name string `json:"name"`
	Src  string `json:"src"`
}

// catalog lists the TML elements with their attributes and the values of
// enum attributes, in the schema form of the CodeMirror XML mode.
func catalog() string {
	type attr struct {
		Name   string   `json:"name"`
		Values []string `json:"values,omitempty"`
	}
	type elem struct {
		Name       string   `json:"name"`
		Top        bool     `json:"top,omitempty"`
		Attributes []attr   `json:"attributes"`
		Children   []string `json:"children,omitempty"`
	}
	var global []attr
	for _, a := range tml.GlobalAttrs() {
		global = append(global, attr{a.Name, a.Enum})
	}
	var out []elem
	for _, c := range tml.Components() {
		e := elem{Name: c.Name, Top: c.Name == "tml", Children: c.Children}
		for _, a := range c.Attrs {
			e.Attributes = append(e.Attributes, attr{a.Name, a.Enum})
		}
		if c.Name != "tml" {
			e.Attributes = append(e.Attributes, global...)
		}
		out = append(out, e)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// config picks the dark or the light look before the terminal starts. A
// page with a store key reads a theme the person picked from localStorage
// first.
func config(title, store string) string {
	a, _ := json.Marshal(map[string]any{"dark": appearance("dark", title), "light": appearance("light", title)})
	pick := "var l=window.matchMedia&&matchMedia('(prefers-color-scheme: light)').matches;"
	if store != "" {
		pick += "try{var t=localStorage.getItem('" + store + "');if(t)l=t==='light'}catch(e){}" +
			"document.documentElement.dataset.theme=l?'light':'dark';"
	}
	return "(function(){var a=" + string(a) + ";" + pick +
		"var p=l?a.light:a.dark;" +
		"var w=window.innerWidth||800;if(w<672)p=Object.assign({},p,{fontSize:Math.max(8,Math.floor(w/48))});" +
		"window.__sipConfig={appearance:p};" +
		"try{if(!localStorage.getItem('sip-web-settings'))localStorage.setItem('sip-web-settings',JSON.stringify({transport:'websocket'}))}catch(e){}" +
		"document.documentElement.style.background=p.theme.background;})();"
}

var ansiNames = []string{"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
	"brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"}

func appearance(theme, title string) map[string]any {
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
	return map[string]any{"theme": t, "chrome": chrome, "title": title, "cursorStyle": "bar"}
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
