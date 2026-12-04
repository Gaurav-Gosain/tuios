package session

import (
	"encoding/json"
	"errors"

	"tuios.dev/tml"

	"github.com/Gaurav-Gosain/tuios/internal/diffview"
)

// Renderer draws the pictures a daemon serves, such as a TML surface for
// capture-pane. tuios sets one with SetRenderer before it runs a daemon.
// tuios-server sets none, so it has no drawing code in it, and a verb that
// has to draw answers ErrVerbCannotRender.
type Renderer interface {
	DrawTML(doc *tml.Node, req TMLDraw) (string, error)
}

// TMLDraw is the box and the state DrawTML draws a TML surface with.
type TMLDraw struct {
	Width, Height int
	Popup         bool
	State         json.RawMessage
	View          json.RawMessage
	Styled        bool
}

// ErrVerbCannotRender reports a verb that has to draw in a daemon built
// without a Renderer.
const ErrVerbCannotRender = "cannot_render"

const cannotRenderText = "This build cannot render this. Run it with tuios."

var (
	renderer      Renderer
	errCannotDraw = errors.New("no renderer in this build")
)

// SetRenderer sets the Renderer of every daemon in this process. Call it
// before a daemon runs.
func SetRenderer(r Renderer) { renderer = r }

type verbRender struct {
	When      string `json:"when"`
	Available bool   `json:"available"`
}

func highlights() bool { return diffview.Enabled }

func describeRender(when string) *verbRender {
	switch when {
	case "":
		return nil
	case "highlight":
		return &verbRender{When: when, Available: diffview.Enabled}
	}
	return &verbRender{When: when, Available: renderer != nil}
}
