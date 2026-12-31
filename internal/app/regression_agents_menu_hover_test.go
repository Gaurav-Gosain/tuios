package app

import (
	"strconv"
	"testing"
)

func TestAgentsMachineMenuKeepsTheRowUnderThePointer(t *testing.T) {
	forgetSidebarState(t)
	m := inboxOS(t, zeroSettle())
	for i := 1; i <= 10; i++ {
		m.FederationHosts = append(m.FederationHosts, FederationHost{Name: "host" + strconv.Itoa(i)})
	}
	m.cockpitOpenMenu("scope")
	ck := &m.Inbox.ck
	ck.anchors = map[string]ckAnchor{"scope": {x: 12, w: 20}}
	l := m.cockpitLook()
	c := ck.canvas.reset(100, 10, l.canvas)
	m.drawCockpitMenu(c, l, 2)
	d := ck.menu.dd
	x, y := d.x0+3, d.rowY0+d.rows-1
	if i, ok := d.RowAt(x, y); !ok || i != 6 {
		t.Fatalf("Expected the fifth linked machine. Got row %d.", i)
	}
	m.CockpitHover(x, y)
	m.drawCockpitMenu(c, l, 2)
	if _, ok := m.CockpitClick(x, y); !ok || m.ckScope() != "host5" {
		t.Fatalf("The click selected %q instead of host5.", m.ckScope())
	}
	m.cockpitOpenMenu("scope")
	m.CockpitMenuKey("end")
	m.drawCockpitMenu(c, l, 2)
	d = ck.menu.dd
	if i, ok := d.RowAt(d.x0+3, d.rowY0+d.rows-1); !ok || i != len(d.items)-1 {
		t.Fatal("End did not reveal the last machine.")
	}
}
