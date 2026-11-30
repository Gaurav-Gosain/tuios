package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

// A local terminal can answer the startup probe after the probe gave up, as
// sixel_probe.go describes for DA1. A kitty terminal on a loaded machine did:
// its graphics answer came after probeTimeout, reached the program's input
// reader and was dropped, and the session drew every picture as cells. The
// probe records that it gave up before kitty answered (KittyLate), the
// terminal is asked once more with the late DA1 question, and the first kitty
// answer that comes before a DA1 reply is taken here.

// kittyLateQuery asks the startup probe's direct transmission question again,
// under the same id, so a late answer to either reads the same way.
const kittyLateQuery = "\x1b_Gi=1,a=q,t=d,f=24,s=1,v=1;AAAA\x1b\\"

// lateKittyQuery is the kitty question to add to the late probe, or "".
func (m *OS) lateKittyQuery() string {
	caps := m.hostCaps()
	if m.Client == ClientSSH || !caps.KittyLate || caps.KittyPinned || caps.CellBoundImages {
		return ""
	}
	return kittyLateQuery
}

// handleLateKittyProbe takes a kitty graphics answer that came after the
// startup probe gave up. It reports whether msg was one it used. A DA1 reply
// ends the wait: everything asked before it has been answered by then.
func (m *OS) handleLateKittyProbe(msg tea.Msg) bool {
	caps := m.hostCaps()
	if !caps.KittyLate {
		return false
	}
	switch ev := msg.(type) {
	case uv.PrimaryDeviceAttributesEvent:
		caps.KittyLate = false
		return false
	case uv.KittyGraphicsEvent:
		if m.Client == ClientSSH || caps.KittyPinned || caps.CellBoundImages {
			return false
		}
		ok := strings.HasPrefix(string(ev.Payload), "OK")
		switch ev.Options.ID {
		case 1:
			if ok && !caps.KittyGraphics {
				m.enableLateKitty()
			}
		case animationProbeAccept:
			m.lateAnimationOK = ok
		case animationProbeReject:
			if m.lateAnimationOK && !ok && caps.KittyGraphics && !caps.KittyAnimation {
				caps.KittyAnimation = true
				m.publishGraphics()
			}
		default:
			return false
		}
		return true
	}
	return false
}

// enableLateKitty turns kitty graphics on for a host whose answer came late.
// Nothing has been sent to the host as a picture yet: images drawn as cells
// until now stay cells, and the next ones go out as pictures.
func (m *OS) enableLateKitty() {
	caps := m.hostCaps()
	caps.KittyGraphics = true
	if kp := m.KittyPassthrough; kp != nil {
		kp.mu.Lock()
		kp.enabled = true
		kp.mu.Unlock()
	}
	if sp := m.SixelPassthrough; sp != nil {
		sp.SetHostSixel(caps.SixelGraphics)
	}
	m.LogInfo("host answered the kitty graphics probe late: kitty graphics on")
	m.refreshKittyPlaceholderMode()
	m.publishGraphics()
}

// publishGraphics tells the emulators and the daemon what the host draws now.
func (m *OS) publishGraphics() {
	caps := m.hostCaps()
	terminal.SetGraphicsCapabilities(
		m.KittyPassthrough != nil && m.KittyPassthrough.IsEnabled(),
		m.SixelPassthrough != nil && m.SixelPassthrough.IsEnabled(),
		caps.KittyAnimation,
	)
	if client := m.DaemonClient; client != nil {
		sixel, kitty, symbols := caps.SixelGraphics, caps.KittyGraphics, drawsSymbols(m.Settings.ImageSymbols, caps)
		go func() { _ = client.ReportGraphics(sixel, kitty, symbols) }()
	}
}
