package page

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

var (
	foreign  = regexp.MustCompile("(?s)<foreignObject([^>]*)>(.*?)</foreignObject>")
	anyTag   = regexp.MustCompile("(?s)<[^>]*>")
	property = regexp.MustCompile(`([a-zA-Z-]+)\s*=\s*"([^"]*)"`)
)

func drawWords(svg []byte) []byte {
	if !bytes.Contains(svg, []byte("<foreignObject")) {
		return svg
	}
	return foreign.ReplaceAllFunc(svg, func(part []byte) []byte {
		m := foreign.FindSubmatch(part)
		words := strings.Join(strings.Fields(html.UnescapeString(anyTag.ReplaceAllString(string(m[2]), " "))), " ")
		if words == "" {
			return nil
		}
		at := map[string]string{"font-weight": "400", "font-family": "sans-serif", "color": "#000"}
		for _, a := range property.FindAllStringSubmatch(string(m[1]), -1) {
			at[a[1]] = a[2]
		}
		for rule := range strings.SplitSeq(at["style"], ";") {
			if name, v, ok := strings.Cut(rule, ":"); ok {
				at[strings.TrimSpace(name)] = strings.TrimSpace(v)
			}
		}
		number := func(name string, other float64) float64 {
			if v, err := strconv.ParseFloat(strings.TrimSuffix(at[name], "px"), 64); err == nil {
				return v
			}
			return other
		}
		size := number("font-size", 16)
		x, anchor := number("x", 0), "start"
		switch at["text-align"] {
		case "center":
			x, anchor = x+number("width", 0)/2, "middle"
		case "right":
			x, anchor = x+number("width", 0), "end"
		}
		return fmt.Appendf(nil, `<text x="%g" y="%g" font-size="%g" font-weight="%s" font-family="%s" fill="%s" text-anchor="%s">%s</text>`,
			x, number("y", 0)+size*(number("line-height", 1.2)/2+0.35), size, html.EscapeString(at["font-weight"]), html.EscapeString(at["font-family"]), html.EscapeString(at["color"]), anchor, html.EscapeString(words))
	})
}
