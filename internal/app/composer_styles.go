package app

import (
	"image/color"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

func composerStyles(pal chromekit.Palette) composer.Styles {
	st := composer.Styles{
		Field:     pal.Card,
		Text:      pal.Fg,
		Muted:     pal.FgMute,
		Dim:       pal.FgDim,
		Key:       pal.AccentBright,
		Accent:    pal.Accent,
		Warning:   pal.Warning,
		Selected:  pal.RowSel,
		Selection: pal.Selected,
		ASCII:     chromekit.UseASCII(),
		Sigil:     strings.TrimSuffix(chromekit.FieldSigil(), " "),
		Readable:  chromekit.Readable,
	}
	if pal.Depth == chromekit.Depth16 {
		st.Plain, st.Reverse, st.Underline = true, composerReverse, composerUnderline
	} else {
		st.Blend = composerBlend
	}
	return st
}

func composerBlend(a, b color.Color, t float64) color.Color {
	return chromekit.Shown(chromekit.MixColors(a, b, t))
}

func composerReverse(row string, width int) string {
	return chromekit.Palette{Depth: chromekit.Depth16}.Row(row, width, chromekit.RowState{Cursor: true, Focused: true}, nil)
}

func composerUnderline(span string, _ int) string {
	return chromekit.Palette{Depth: chromekit.Depth16}.Mark(span, chromekit.RowState{Cursor: true})
}

func composerHints(hints []composer.Hint) []overlay.Hint {
	out := make([]overlay.Hint, len(hints))
	for i, h := range hints {
		out[i] = overlay.Hint{Key: h.Key, Label: h.Label}
		if h.Optional {
			out[i].Priority = overlay.HintOptional
		}
	}
	return out
}
