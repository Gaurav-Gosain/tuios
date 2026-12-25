package app

import "charm.land/lipgloss/v2"

type heldLayer struct{ last *lipgloss.Layer }

func (h *heldLayer) layer(id, content string, x, y, z int) *lipgloss.Layer {
	if l := h.last; l != nil && l.GetID() == id && l.GetX() == x && l.GetY() == y && l.GetZ() == z && l.GetContent() == content {
		return l
	}
	h.last = lipgloss.NewLayer(content).X(x).Y(y).Z(z).ID(id)
	return h.last
}
