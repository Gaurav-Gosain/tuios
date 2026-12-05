// Package termview is the pane view that guios and tuios-mobile share: a
// pane's stream from the daemon into tuios's own emulator (tuios.dev/vt),
// and what a view does with it. It keeps the scrollback position, the
// selection and the key bar's latched modifiers, encodes keys, pastes and
// the mouse in the modes the pane asked for, and gives a Frame of styled
// runs that an app paints.
//
// The package draws nothing and holds no platform code. Each app paints a
// Frame with its own toolkit.
package termview
