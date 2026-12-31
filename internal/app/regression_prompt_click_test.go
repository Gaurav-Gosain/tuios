package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestClickOutsidePromptSendsCancellation(t *testing.T) {
	m := &OS{}
	sent := false
	m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		sent = verb == "answer-prompt" && p["request_id"] == "p" && p["cancel"] == true
		return nil, nil
	}, func() string { return "test" })
	m.setPrompt(session.PromptPayload{Prompt: &session.PromptRequest{ID: "p", Kind: session.PromptInput, Title: "Name"}})
	m.reconcileOverlayZOrder()
	m.addOverlayPanel(overlayPanelHit{Kind: "palette", OriginX: 5, OriginY: 5, Geo: overlay.Geometry{Width: 30, Height: 7}})
	taken, cmd := m.OverlayMouseClick(0, 0, false)
	if !taken || cmd == nil || m.PromptOpen() {
		t.Fatal("The click did not return a cancellation.")
	}
	cmd()
	if !sent {
		t.Fatal("The prompt did not receive a cancellation.")
	}
}
