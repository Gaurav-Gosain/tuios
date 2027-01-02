module tuios.dev/cell/bench

go 1.27.3

require (
	charm.land/lipgloss/v2 v2.1.1
	github.com/charmbracelet/colorprofile v0.4.3
	github.com/charmbracelet/ultraviolet v0.0.0-20261119151026-8ecbcf0e188c
	github.com/charmbracelet/x/ansi v0.11.10
	tuios.dev/cell v0.0.0
	tuios.dev/cellstr v0.0.0
	tuios.dev/vt v0.3.4-0.20261231145504-c5093e6a9dd3
)

require (
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/mattn/go-runewidth v0.0.30 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/xo/terminfo v1.0.0 // indirect
	go.mitchellh.com/libghostty v0.0.0-20261210190507-cb560b30038f // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	tuios.dev/progstatus v0.1.2-0.20261209150411-4c6e83d4d0de // indirect
)

replace tuios.dev/cell => ../

replace tuios.dev/cellstr => ../../cellstr

replace tuios.dev/vt => ../../vt
