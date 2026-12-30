package transcriptview

import "testing"

func TestQueueCommandsInTranscripts(t *testing.T) {
	for input, want := range map[string]string{
		"list": "", "ls": "", "rm id": "",
		"-- list": "list", "continue": "continue",
	} {
		got := AgentCallsOf("Bash", "tuios queue -w build "+input, nil)
		if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || got[0].Text != want) {
			t.Errorf("%q gave %v, want %q", input, got, want)
		}
	}
}
