//go:build mygo0

package main

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func at(d time.Duration) int64 { return now.Add(-d).UnixMilli() }

func authTalk() []appui.Entry {
	return []appui.Entry{
		{ID: "a1", At: at(14 * time.Minute), Role: "user", Kind: "text", Text: "Why do some users get signed out after 30 seconds?"},
		{ID: "a2", At: at(14 * time.Minute), Role: "assistant", Kind: "text", Text: "I'll start with the code that decides when a token is stale."},
		{ID: "a3", Role: "assistant", Kind: "tool_call", Tool: "Grep", Target: "ExpiresAt", Status: "ok", ToolID: "t1"},
		{ID: "a4", Role: "tool", Kind: "tool_result", Status: "ok", ToolID: "t1", Text: "internal/auth/token.go:42\ninternal/auth/token.go:88\ninternal/auth/token_test.go:31"},
		{ID: "a5", Role: "assistant", Kind: "tool_call", Tool: "Read", Target: "internal/auth/token.go", Status: "ok", ToolID: "t2"},
		{ID: "a6", Role: "tool", Kind: "tool_result", Status: "ok", ToolID: "t2", Text: "func (t Token) Stale() bool {\n\treturn time.Now().Before(t.ExpiresAt)\n}"},
		{ID: "a7", Role: "assistant", Kind: "tool_call", Tool: "Read", Target: "internal/auth/refresh.go", Status: "ok", ToolID: "t3"},
		{ID: "a8", At: at(13 * time.Minute), Role: "assistant", Kind: "text", Text: "The bug is in `Stale`. It compares with the **expiry time** and not with the start of the refresh window, so a token never refreshes early:\n\n```go\nfunc (t Token) Stale() bool {\n\treturn time.Now().Before(t.ExpiresAt)\n}\n```\n\nTwo changes fix it:\n\n1. Refresh when less than `refreshSkew` is left.\n2. Add a test for a token that is exactly 29 seconds old."},
		{ID: "a9", At: at(12 * time.Minute), Role: "user", Kind: "text", Text: "Do it. Keep the skew at 30 seconds."},
		{ID: "a10", Role: "assistant", Kind: "tool_call", Tool: "Edit", Target: "internal/auth/token.go", Status: "ok", ToolID: "t4", Diff: &transcriptview.Diff{
			File: "internal/auth/token.go", Added: 6, Removed: 1, Hunks: []transcriptview.Hunk{{OldStart: 40, NewStart: 40, Lines: []transcriptview.DiffLine{
				{Op: " ", Text: "// Stale reports whether the token needs a refresh."},
				{Op: " ", Text: "func (t Token) Stale() bool {"},
				{Op: "-", Text: "\treturn time.Now().Before(t.ExpiresAt)"},
				{Op: "+", Text: "\treturn t.ExpiresWithin(refreshSkew)"},
				{Op: " ", Text: "}"},
				{Op: "+", Text: ""},
				{Op: "+", Text: "// ExpiresWithin reports whether less than d is left."},
				{Op: "+", Text: "func (t Token) ExpiresWithin(d time.Duration) bool {"},
				{Op: "+", Text: "\treturn time.Until(t.ExpiresAt) <= d"},
				{Op: "+", Text: "}"},
			}}}}},
		{ID: "a11", Role: "assistant", Kind: "tool_call", Tool: "Edit", Target: "internal/auth/token_test.go", Status: "ok", ToolID: "t5", Diff: &transcriptview.Diff{
			File: "internal/auth/token_test.go", Added: 18, Removed: 0, Hunks: []transcriptview.Hunk{{OldStart: 60, NewStart: 60, Lines: []transcriptview.DiffLine{
				{Op: "+", Text: "func TestTokenRefreshesAt29Seconds(t *testing.T) {"},
				{Op: "+", Text: "}"},
			}}}}},
		{ID: "a12", At: at(time.Minute), Role: "assistant", Kind: "text", Text: "Both changes are in. I'll run the auth tests now."},
		{ID: "a13", Role: "assistant", Kind: "tool_call", Tool: "Bash", Target: "go test ./internal/auth/... -run Refresh -count=1", Status: "running", ToolID: "t6"},
	}
}

func billingTalk() []appui.Entry {
	return []appui.Entry{
		{ID: "b1", At: at(9 * time.Minute), Role: "user", Kind: "text", Text: "Split the billing package into invoices and payments. Keep the public API."},
		{ID: "b2", At: at(9 * time.Minute), Role: "assistant", Kind: "todos", Tool: "TodoWrite", Status: "ok", Todos: []transcriptview.Todo{
			{Text: "List what other packages import", Status: "completed"},
			{Text: "Move invoices to their own package", Status: "completed"},
			{Text: "Move payments to their own package", Status: "in_progress"},
			{Text: "Run the full test suite", Status: "pending"},
		}},
		{ID: "b3", Role: "assistant", Kind: "tool_call", Tool: "Bash", Target: "rg -l internal/billing", Status: "ok", ToolID: "u1"},
		{ID: "b4", Role: "assistant", Kind: "tool_call", Tool: "Bash", Target: "go build ./...", Status: "error", ToolID: "u2"},
		{ID: "b5", Role: "tool", Kind: "tool_result", Status: "error", ToolID: "u2", Text: "internal/api/checkout.go:18:2: undefined: billing.Invoice"},
		{ID: "b6", Role: "assistant", Kind: "tool_call", Tool: "Read", Target: "internal/api/checkout.go", Status: "ok", ToolID: "u3"},
		{ID: "b7", At: at(4 * time.Minute), Role: "assistant", Kind: "text", Text: "Checkout still uses the old name. I'll keep an alias in `billing`, so callers do not change."},
		{ID: "b8", Role: "assistant", Kind: "tool_call", Tool: "Edit", Target: "internal/billing/alias.go", Status: "ok", ToolID: "u4", Diff: &transcriptview.Diff{File: "internal/billing/alias.go", Added: 9, Removed: 0}},
	}
}

func flakyTalk() []appui.Entry {
	return []appui.Entry{
		{ID: "f1", At: at(11 * time.Minute), Role: "user", Kind: "text", Text: "TestUploadRetry fails about once in 20 runs. Find out why."},
		{ID: "f2", Role: "assistant", Kind: "thinking", Text: "The failure needs load. I will run the test many times with the race detector."},
		{ID: "f3", Role: "assistant", Kind: "tool_call", Tool: "Bash", Target: "go test -race -run TestUploadRetry -count=200 ./upload", Status: "error", ToolID: "v1"},
		{ID: "f4", Role: "tool", Kind: "tool_result", Status: "error", ToolID: "v1", Text: "WARNING: DATA RACE\nWrite at 0x00c0001b4018 by goroutine 31\n  upload/queue.go:77\nFAIL\tupload\t41.2s"},
		{ID: "f5", Role: "assistant", Kind: "tool_call", Tool: "Read", Target: "upload/queue.go", Status: "ok", ToolID: "v2"},
		{ID: "f6", At: at(2 * time.Minute), Role: "assistant", Kind: "text", Text: "The upload queue has a race. A retry can start before the first attempt releases its slot.\n\n- **Quarantine** the test now, and fix the queue later.\n- **Fix the race.** This changes `queue.go` and takes longer."},
	}
}

func longTalk() []appui.Entry {
	var out []appui.Entry
	for i := range 3 {
		for _, e := range authTalk() {
			e.ID += "-" + string(rune('a'+i))
			if e.ToolID != "" {
				e.ToolID += "-" + string(rune('a'+i))
			}
			out = append(out, e)
		}
	}
	return out
}

func (f *fixture) Transcript(machine, session, window, after, before string) (appui.Page, error) {
	if f.refuse != nil {
		return appui.Page{}, f.refuse
	}
	if before != "" {
		return appui.Page{}, nil
	}
	if after != "" {
		return appui.Page{Cursor: after}, nil
	}
	switch window {
	case "w1":
		if f.long {
			return appui.Page{Entries: longTalk(), Cursor: "c1", Older: "o1"}, nil
		}
		return appui.Page{Entries: authTalk(), Cursor: "c1"}, nil
	case "w3":
		return appui.Page{Entries: flakyTalk(), Cursor: "c1"}, nil
	case "w4":
		return appui.Page{Entries: billingTalk(), Cursor: "c1"}, nil
	case "w5":
		return appui.Page{Cursor: "c1"}, nil
	}
	return appui.Page{Entries: billingTalk()[:1], Cursor: "c1"}, nil
}

func noGrant() error {
	return &dc.VerbCallError{Code: "forbidden", Message: "agent-transcript is refused", Hint: &dc.VerbHint{Missing: []string{"transcripts"}, Table: "[hosts.tablet]"}}
}

func noTranscript() error {
	return &dc.VerbCallError{Code: "no_transcript", Message: "window has no transcript"}
}
