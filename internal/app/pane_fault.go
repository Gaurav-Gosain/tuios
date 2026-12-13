package app

import "github.com/Gaurav-Gosain/tuios/internal/terminal"

func (m *OS) primeFaultedPanes() {
	n := terminal.EmulatorFaults()
	if n == m.emulatorFaultsSeen {
		return
	}
	m.emulatorFaultsSeen = n
	for _, w := range m.Windows {
		if w == nil || !w.TakeEmulatorFault() {
			continue
		}
		m.LogError("The terminal emulator of window %s failed. The window is loaded again from the daemon.", shortID(w.ID))
		m.ResyncPaneStream(w.PTYID)
		w.MarkContentDirty()
	}
}
