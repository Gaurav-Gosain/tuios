// Package sessionrender is the drawing code a tuios daemon serves pictures
// with. It stays out of internal/session, so a daemon built without it
// (tuios-server) has no loom in it. cmd/tuios sets it with
// session.SetRenderer.
package sessionrender

import (
	"encoding/json"

	"tuios.dev/loom"
	"tuios.dev/tml"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/tmldraw"
)

// Renderer is the session.Renderer of the tuios binary.
type Renderer struct{}

// DrawTML draws a TML surface as an attached client draws it.
func (Renderer) DrawTML(doc *tml.Node, req session.TMLDraw) (string, error) {
	placement := "pane"
	if req.Popup {
		placement = "popup"
	}
	return tmldraw.Draw(doc, tmldraw.Options{
		Width: req.Width, Height: req.Height, Inset: true,
		Placement: placement,
		State:     req.State,
		View:      decodeView(req.View),
		Styled:    req.Styled,
		Palette:   tmldraw.Palette(theme.UI(), false),
	})
}

func decodeView(raw json.RawMessage) *loom.View {
	if len(raw) == 0 {
		return nil
	}
	var v loom.View
	if jsonx.Unmarshal(raw, &v) != nil {
		return nil
	}
	v.Text, v.Caret = nil, nil
	return &v
}
