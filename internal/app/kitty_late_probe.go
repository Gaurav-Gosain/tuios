package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const kittyLateQuery = "\x1b_Gi=1,a=q,t=d,f=24,s=1,v=1;AAAA\x1b\\"

func (m *OS) lateKittyQuery() string {
	caps := m.hostCaps()
	if m.Client == ClientSSH || !caps.KittyLate || caps.KittyPinned || caps.CellBoundImages {
		return ""
	}
	return kittyLateQuery
}

func (m *OS) handleLateKittyProbe(msg tea.Msg) bool {
	caps := m.hostCaps()
	if !caps.KittyLate {
		return false
	}
	switch ev := msg.(type) {
	case uv.PrimaryDeviceAttributesEvent:
		if caps.PendingDA1 > 0 {
			caps.PendingDA1--
		}
		if caps.PendingDA1 == 0 {
			caps.KittyLate = false
		}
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

func (m *OS) enableLateKitty() {
	caps := m.hostCaps()
	caps.KittyGraphics = true
	caps.KittyPlaceholders = caps.HostPlaceholders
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
