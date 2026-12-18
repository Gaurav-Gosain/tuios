package ui

import "tuios.dev/cell"

// Shared slots for text and surfaces. Parts that draw plain text on their
// container's ground use these, so a look restyles all of them at once.
var (
	// Surface is a ground fill with body ink.
	Surface = DefineSlot("surface", Spec{Fg: Ink, Bg: Fill})
	// TextInk is body text on the current ground.
	TextInk = DefineSlot("text", Spec{Fg: Ink, Bg: Fill})
	// TextStrong is bold body text: titles.
	TextStrong = DefineSlot("text.strong", Spec{Fg: Ink, Bg: Fill, Attrs: cell.Bold})
	// TextMuted is secondary text: labels and column heads.
	TextMuted = DefineSlot("text.muted", Spec{Fg: Muted, Bg: Fill})
	// TextFaint is times, counts and keys.
	TextFaint = DefineSlot("text.faint", Spec{Fg: Faint, Bg: Fill})
	// TextTone is text in a tone: TextTone.Tone(ui.Danger).
	TextTone = DefineSlot("text.tone", Spec{Fg: Text, Bg: Fill, Tone: Accent})
	// TextMatch marks the matched letters of a search.
	TextMatch = DefineSlot("text.match", Spec{Fg: Text, Bg: Fill, Tone: Accent, Attrs: cell.Bold})
	// Line is a hairline separator.
	Line = DefineSlot("line", Spec{Fg: Border, Bg: Fill})
	// TextSelection is selected text. Draw it in the token.Selected state,
	// with token.Focused added while its part has focus.
	TextSelection = DefineSlot("text.selection", Spec{Fg: Ink, Bg: Fill})
)
