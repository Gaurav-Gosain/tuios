package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func longMenu(t *testing.T) *OS {
	t.Helper()
	it := item("1", session.AttentionQuestion, "work", "w-9", "Question 1", time.Now().Add(-time.Minute).UnixNano())
	pk := &session.PromptPeek{Found: true, Answerable: true, PromptID: "abc", Harness: "antigravity", Kind: harness.PromptKindQuestion,
		Actions: []string{harness.ActionChoose, harness.ActionText}, Options: []harness.Option{{N: 1, Label: "Yes"}, {N: 2, Label: "No"}}, Detail: []string{"Question 1"}}
	for range 8 {
		pk.Detail = append(pk.Detail, "Report"+strings.Repeat(" ", 17)+strings.Repeat("a", 55)+".go")
	}
	m, _ := approvalsOS(t, it)
	m.Inbox.approvals.question = inboxQuestionView{itemID: it.ID, summary: it.Summary, peek: pk}
	m.cockpitTouch()
	return m
}

func TestPromptLongMenuKeepsDigits(t *testing.T) {
	m := longMenu(t)
	got := drawn(m)
	for _, word := range []string{"Question 1", "Report" + strings.Repeat(" ", 17) + "a", "1  Yes", "2  No", "Write in"} {
		if !strings.Contains(got, word) {
			t.Errorf("missing %q", word)
		}
	}
	m.InboxNumber(1)
	if m.Inbox.Peek == nil {
		t.Fatalf("digit 1 did not open the answer flow:\n%s", got)
	}
}

func longHandoff(t *testing.T) *OS {
	t.Helper()
	it := item("1", session.AttentionApproval, "work", "w-9", "approve Bash: cat <<EOF hello EOF", time.Now().Add(-time.Minute).UnixNano())
	it.Parent = &session.PaneRef{Session: "work", Window: "w-lead"}
	pk := &session.PromptPeek{Found: true, Answerable: true, PromptID: "abc", Actions: []string{harness.ActionApprove, harness.ActionDeny}, Lead: "lead", Lines: []string{"Bash command", "cat <<EOF"}}
	for range 16 {
		pk.Lines = append(pk.Lines, "    hello")
	}
	pk.Lines = append(pk.Lines, "EOF", "Do you want to proceed?")
	m, _ := approvalsOS(t, it)
	m.Inbox.approvals.question = inboxQuestionView{itemID: it.ID, summary: it.Summary, peek: pk}
	m.cockpitTouch()
	return m
}

func TestPromptLongHandoffKeepsButton(t *testing.T) {
	m := longHandoff(t)
	got := drawn(m)
	if !strings.Contains(got, "Let “lead” answer this one") || !strings.Contains(got, "    hello") || !strings.Contains(got, "…") {
		t.Fatalf("the handoff or the preview is missing:\n%s", got)
	}
	for _, h := range m.Inbox.ck.hits {
		if h.kind == ckHitAction && h.action == "let-lead" && h.x1 > h.x0 && h.y0 >= 0 && h.y0 < m.Height {
			return
		}
	}
	t.Fatal("the handoff has no mouse target")
}

func TestPromptShowsLiteralShifts(t *testing.T) {
	for _, cmd := range []string{"echo $((1 << 3))", "((n <<= 2))", "cat <<< 'word'", "echo '<<EOF'", `printf "%s" "<<EOF"`} {
		it := heldApproval("1", "")
		it.Summary = "approve Bash: " + cmd
		m, _ := approvalsOS(t, it)
		if got := drawn(m); !strings.Contains(got, cmd) {
			t.Errorf("missing %q", cmd)
		}
	}
}
