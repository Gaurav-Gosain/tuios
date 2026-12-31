package session

import "testing"

func TestAttachedWindowKeepsItsPaneIDAndIndex(t *testing.T) {
	_, socket, _, second, _ := scopeFixture(t)
	client := attachTestClient(t, "a")
	client.OnRemoteCommand(func(p *RemoteCommandPayload) error {
		if p.TapeCommand != "GetWindow" {
			return client.SendCommandResult(p.RequestID, true, "ok")
		}
		return client.SendCommandResultWithData(p.RequestID, true, "ok", map[string]any{"id": second, "cursor_x": 3})
	})
	c := dialVerb(t, socket)
	got := result(t, callP(c, t, "get-window", map[string]any{"session": "a", "window": second}))
	if got["window_id"] != second || got["index"] != float64(1) || got["agent_state"] == nil {
		t.Errorf("The daemon omitted window details. Got %v.", got)
	}
	if got["id"] != second || got["cursor_x"] != float64(3) {
		t.Errorf("The daemon omitted the attached client's fields. Got %v.", got)
	}
}
