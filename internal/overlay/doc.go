// Package overlay provides composable, framework-agnostic building blocks for
// borderless floating overlay panels rendered with charm.land/lipgloss/v2.
//
// The design is deliberately borderless: a panel is a solid Surface-filled
// rectangle whose neutrals step by luminance (Canvas < Panel < Surface < Card)
// so it reads as a raised, floating surface without box-drawing characters.
// Selection is shown with a full-width highlight bar rather than an arrow, and
// an inset accent title chip identifies the panel. At 16 colours, where a
// surface cannot be told from the terminal's own background, a panel draws a
// hairline frame instead and a selected row is reverse video (see chromekit.Depth).
//
// Every renderer returns both the rendered string and a Geometry describing the
// panel-relative rectangles of its interactive regions (title bar, tabs, body
// origin), so a host can hit-test mouse events without duplicating layout math.
//
// The colour tokens, the Palette and the chrome glyphs it draws with live in
// package chromekit, which builds without lipgloss.
//
// The package holds no tuios state and depends only on chromekit, lipgloss,
// the charm x packages and the standard library, so it can be lifted out into
// a standalone module.
package overlay
