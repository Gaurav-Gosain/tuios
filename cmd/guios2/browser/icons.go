package browser

import "github.com/Gaurav-Gosain/mygo/v2/ui"

func icon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	backIcon    = icon(`<path d="M10 3.5 5.5 8l4.5 4.5"/>`)
	forwardIcon = icon(`<path d="M6 3.5 10.5 8 6 12.5"/>`)
	reloadIcon  = icon(`<path d="M13 8a5 5 0 1 1-1.46-3.54"/><path d="M13 2.5v3h-3"/>`)
	closeIcon   = icon(`<path d="M4.5 4.5l7 7M11.5 4.5l-7 7"/>`)
	globeIcon   = icon(`<circle cx="8" cy="8" r="5.5"/><path d="M2.5 8h11M8 2.5c1.6 1.6 2.4 3.4 2.4 5.5S9.6 11.9 8 13.5C6.4 11.9 5.6 10.1 5.6 8S6.4 4.1 8 2.5z"/>`)
	searchIcon  = icon(`<circle cx="7" cy="7" r="4"/><path d="M10 10l3.5 3.5"/>`)
	upIcon      = icon(`<path d="M3.5 10 8 5.5l4.5 4.5"/>`)
	downIcon    = icon(`<path d="M3.5 6 8 10.5 12.5 6"/>`)
)
