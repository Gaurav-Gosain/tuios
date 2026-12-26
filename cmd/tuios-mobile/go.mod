module github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile

go 1.27.3

toolchain go1.27.5

require (
	github.com/Gaurav-Gosain/mygo v0.11.1-tuios.8
	github.com/Gaurav-Gosain/tuios v0.0.0
	golang.org/x/crypto v0.61.0
	golang.org/x/image v0.48.0
	tuios.dev/progstatus v0.1.2-0.20261209150411-4c6e83d4d0de
	tuios.dev/trp v0.0.0-20261223001110-fec000638166
	tuios.dev/vt v0.3.4-0.20261226041857-a9d07ef5d1cc
)

require (
	charm.land/lipgloss/v2 v2.1.1 // indirect
	charm.land/tone v0.2.0 // indirect
	github.com/ProtonMail/go-crypto v1.4.1 // indirect
	github.com/adrg/xdg v0.5.3 // indirect
	github.com/alecthomas/chroma/v2 v2.27.0 // indirect
	github.com/anmitsu/go-shlex v0.0.0-20200514113438-38f4b401e2be // indirect
	github.com/charmbracelet/colorprofile v0.4.3 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20261119151026-8ecbcf0e188c // indirect
	github.com/charmbracelet/x/ansi v0.11.10 // indirect
	github.com/charmbracelet/x/conpty v0.2.0 // indirect
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/charmbracelet/x/xpty v0.1.4 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/cloudflare/circl v1.6.2 // indirect
	github.com/creack/pty v1.1.24 // indirect
	github.com/dlclark/regexp2/v2 v2.2.1 // indirect
	github.com/ebitengine/purego v0.11.2 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/klauspost/compress v1.18.6 // indirect
	github.com/lrstanley/bubbletint/v2 v2.0.2 // indirect
	github.com/lrstanley/go-nf v0.0.0-20261113000353-c3e5e7061bf4 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/lufia/plan9stats v0.0.0-20260627054121-477a66015f15 // indirect
	github.com/mattn/go-runewidth v0.0.30 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/power-devops/perfstat v0.0.0-20260805114148-88456608a4f6 // indirect
	github.com/quic-go/quic-go v0.63.0 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/shirou/gopsutil/v4 v4.26.10 // indirect
	github.com/tklauser/go-sysconf v0.4.0 // indirect
	github.com/tklauser/numcpus v0.12.0 // indirect
	github.com/ulikunitz/xz v0.5.15 // indirect
	github.com/xo/terminfo v1.2.0 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
	go.digitalxero.dev/rpm v0.3.4 // indirect
	go.mitchellh.com/libghostty v0.0.0-20261123035439-5bbe1d0d0990 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	tuios.dev/acp v0.0.0-20261130094043-6ac74451a826 // indirect
	tuios.dev/cell v0.0.0-20261226010725-61fe6f48e0e8 // indirect
	tuios.dev/cellstr v0.0.0-20261225222017-2e40ed587d74 // indirect
	tuios.dev/glint v0.0.0-20261225233215-9d9e656a6cff // indirect
	tuios.dev/harness v0.0.0-20261225235226-a08f8a0bcb03 // indirect
	tuios.dev/plot v0.2.3-0.20261226010740-beba74522487 // indirect
	tuios.dev/progresume v0.0.0-20261209141111-0b9fab40e3c8 // indirect
	tuios.dev/shot v0.2.2-0.20261223234508-0917a41cf2a6 // indirect
	tuios.dev/swatch v0.1.2-0.20261216104609-f5652c27b97b // indirect
	tuios.dev/tml v0.1.2-0.20261225233214-97f4dc9e30a8 // indirect
	tuios.dev/ui v0.0.0-20261226041857-fa61573c033a // indirect
)

replace github.com/Gaurav-Gosain/tuios => ../..

replace tuios.dev/acp v0.0.0-20261130094043-6ac74451a826 => ../../acp

replace tuios.dev/loom v0.2.3-0.20261130094120-9bdf31caee62 => ../../loom

replace tuios.dev/plot v0.2.3-0.20261130094042-3c9169ea5843 => ../../plot

replace tuios.dev/progresume v0.0.0-20261130094044-7fef5c828482 => ../../progresume

replace tuios.dev/progstatus v0.1.2-0.20261130094043-32eb69752abb => ../../progstatus

replace tuios.dev/shot v0.2.2-0.20261130094043-ead6633242a3 => ../../shot

replace tuios.dev/sketch v0.4.1-0.20261130094054-daf6adf5b5fe => ../../sketch

replace tuios.dev/swatch v0.1.2-0.20261130094043-bc993b250bb5 => ../../swatch

replace tuios.dev/tml v0.1.2-0.20261130094043-7a81a586d69c => ../../tml

replace tuios.dev/harness v0.0.0-20261202034920-56563e6b865f => ../../harness

replace tuios.dev/vt v0.3.4-0.20261204161025-6bdbb16cdbef => ../../vt

replace tuios.dev/trp => ../../trp

tool github.com/Gaurav-Gosain/mygo/cmd/mygo
