package app

import (
	"net/url"
	"path/filepath"
	"strings"

	"tuios.dev/vt/dnd"
)

func (m *OS) fileDragToDesktop(x, y int) bool {
	d := &m.fileDrag
	if !d.Dragging || d.Canceled || !d.HostGesture || d.Src.Host != "" || !m.dndHostOn() || m.dndDrag != nil || m.inAnyRail(x, y) {
		return false
	}
	held := *d
	m.fileDrag = fileDragState{}
	path := filepath.ToSlash(held.Src.Path)
	if held.Src.Dir && !strings.HasSuffix(path, "/") {
		path += "/"
	}
	uri := (&url.URL{Scheme: "file", Path: path}).String() + "\r\n"
	lx, ly, _ := m.PointerToLayout(x, y)
	m.dndDrag = &dndDrag{phase: dndBuilding, relay: true, rail: &held, flags: 1, x: lx, y: ly, sx: x, sy: y,
		mimes:     []string{"text/uri-list", "text/plain"},
		presented: map[int][]byte{0: []byte(uri), 1: []byte(held.Src.Path)}, hostPending: map[int]bool{}}
	dndLog("rail drag of %s leaves the rail: offered to the terminal", held.Src.Name)
	m.dndHostSend(dnd.Command{Type: 'o', Op: 1, Payload: []byte("text/uri-list text/plain")})
	m.dndHostSendData(dnd.Command{Type: 'p', X: 0}, []byte(uri))
	m.dndHostSendData(dnd.Command{Type: 'p', X: 1}, []byte(held.Src.Path))
	m.dndHostImage()
	m.dndHostSend(dnd.Command{Type: 'P', X: -1})
	m.SetPointerShape(PointerGrabbing)
	return true
}

func (m *OS) railDragStarting() bool {
	d := m.dndDrag
	return d != nil && d.rail != nil && d.phase == dndBuilding
}

func (m *OS) railDragTakeBack() {
	if !m.railDragStarting() {
		return
	}
	held := *m.dndDrag.rail
	m.dndHostSend(dnd.Command{Type: 'E', Y: -1})
	m.dndDrag = nil
	held.HostGesture = false
	m.fileDrag = held
}

func (m *OS) railDragEvent(d *dndDrag, cmd dnd.Command) {
	switch cmd.X {
	case 4:
		m.dndDrag = nil
		m.ResetPointerShape()
	case 5:
		data, ok := d.presented[cmd.Y]
		if !ok {
			m.dndHostSend(dnd.Command{Type: 'E', Y: cmd.Y, Payload: dnd.ErrorPayload("ENOENT", "no such MIME type in the drag")})
			return
		}
		m.dndHostSendData(dnd.Command{Type: 'e', Y: cmd.Y}, data)
	}
}
