// Package appui is the UI model the tuios apps share: guios on the desktop
// and tuios-mobile on phones, tablets and foldables. It holds what to show
// and in which order (the Inbox, agents, sessions, machines, a thread, the
// approve flow), the size classes a layout reads, and the design tokens. It
// holds no drawing code and no platform code: each app paints the model with
// its own toolkit. The pane view itself is in the termview package.
package appui
