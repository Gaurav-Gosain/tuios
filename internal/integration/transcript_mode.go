package integration

import (
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// TranscriptMode reads the permission mode that the last turn of a
// conversation ran in, from its transcript. It returns the mode as the options
// that start harness id in it, or nil when the transcript does not say.
func TranscriptMode(id, path string) []string {
	marker := map[string]string{ClaudeCode: `"permissionMode":"`, Codex: codexTurnContext}[id]
	if marker == "" || path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	var rec struct {
		Type    string `json:"type"`
		Mode    string `json:"permissionMode"`
		Payload struct {
			Approval any `json:"approval_policy"`
			Sandbox  struct {
				Type string `json:"type"`
			} `json:"sandbox_policy"`
		} `json:"payload"`
	}
	if line := lastLineWith(f, info.Size(), marker); line == nil || jsonx.Unmarshal(line, &rec) != nil {
		return nil
	}
	if id == ClaudeCode {
		if rec.Mode == "" {
			return nil
		}
		return []string{"--permission-mode", rec.Mode}
	}
	if rec.Type != "turn_context" {
		return nil
	}
	var args []string
	if rec.Payload.Sandbox.Type != "" {
		args = append(args, "--sandbox", rec.Payload.Sandbox.Type)
	}
	if approval, ok := rec.Payload.Approval.(string); ok {
		args = append(args, "--ask-for-approval", approval)
	}
	return args
}
