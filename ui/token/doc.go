// Package token turns at most seven seed colours into every colour a
// terminal interface needs, and fits them to the terminal's colour depth.
//
// Derive builds a Theme in OKLab: an elevation ramp (canvas, sunken, surface,
// raised, overlay) that goes lighter while there is room and darker after,
// three ink tiers relative to any ground, and accent and status families.
// States (hover, pressed, selected, focused, disabled) are bits on a lookup,
// not colours a theme lists.
//
// Fit resolves the theme for truecolor, 256 colours, 16 colours or no colour.
// Contrast floors are measured on the colour the depth shows. At 256 colours
// neighbours on the ramp and the rest, hover and selected look of a ground
// never land on one entry. At 16 colours states become attributes, and status
// falls back to bold and underline marks where the palette's hues collide.
//
// A Fitted theme is immutable. A lookup is an array index.
package token
