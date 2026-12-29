package session

import (
	"encoding/json"
	"testing"
)

func TestLocalRenameKeepsRemoteTargets(t *testing.T) {
	s := &Session{}
	s.setName("review")
	d := &Daemon{manager: &Manager{aliases: map[string]string{"work": "1"}, byID: map[string]*Session{"1": s}}}
	for _, verb := range []string{"send-agent-message", "queue-prompt", "list-queued", "cancel-queued", "claim-task", "release-task", "finish-task", "attach-task", "list-attention"} {
		for _, host := range []string{"build", "", localAttentionHost} {
			raw, err := json.Marshal(map[string]string{"session": "work", "host": host})
			if err != nil {
				t.Fatal(err)
			}
			var result map[string]string
			if err = json.Unmarshal(d.followRenamedSession(verb, raw), &result); err != nil {
				t.Fatal(err)
			}
			want := "review"
			if host == "build" {
				want = "work"
			}
			if result["session"] != want || result["host"] != host {
				t.Errorf("%s on %q has %v, want session %q", verb, host, result, want)
			}
		}
	}
}
