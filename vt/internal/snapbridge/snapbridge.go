package snapbridge

import (
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"
)

// PackScreenFunc encodes an emulator screen directly into snapshot packed rows.
type PackScreenFunc func(term any, width, height int, main bool, styleIndex func(uv.Style, uv.Link) uint32) ([]byte, bool)

// PackScrollbackFunc encodes a ScrollbackCopy directly into snapshot packed rows.
type PackScrollbackFunc func(cp any, styleIndex func(uv.Style, uv.Link) uint32) (blob, wraps, pads []byte, ok bool)

// ApplyScrollbackFunc decodes snapshot packed scrollback directly into an emulator.
type ApplyScrollbackFunc func(term any, blob []byte, skip int, styles []uv.Style, links []uv.Link, rawFg, rawUl []color.Color) (handled bool, err error)

// ApplyScreenFunc decodes a snapshot packed screen directly into an emulator.
type ApplyScreenFunc func(term any, main bool, blob []byte, width, height int, styles []uv.Style, links []uv.Link, rawFg, rawUl []color.Color) (hasRows, handled bool, err error)

// Hooks holds optional fast-path functions registered by package vt.
var (
	PackScreen      PackScreenFunc
	PackScrollback  PackScrollbackFunc
	ApplyScrollback ApplyScrollbackFunc
	ApplyScreen     ApplyScreenFunc
)
