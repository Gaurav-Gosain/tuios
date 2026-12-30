package app

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func answerAndReadAgain(t *testing.T) (*OS, *fakeDaemon, tea.Cmd) {
	t.Helper()
	pk := claudePeek("edit")
	pk.Harness, pk.Detail = "antigravity", []string{"Pending edit"}
	f := &fakeDaemon{peeks: []session.PromptPeek{pk}}
	f.respond = func(map[string]any) (json.RawMessage, error) {
		return json.Marshal(session.PromptResponse{PromptID: pk.PromptID, Sent: "1", SettledBy: "prompt"})
	}
	m := peekOS(t, f)
	m.Width, m.Height = 120, 36
	fetch := m.InboxQuestionFetch()
	if fetch == nil {
		t.Fatal("no initial read")
	}
	m.applyInboxQuestionPeek(fetch().(InboxQuestionPeekMsg))
	if !strings.Contains(crewFrame(m), "Allow in this chat") {
		t.Fatal("missing first menu")
	}
	settleShown(m)
	cmd, ok := m.CockpitAnswerLetter("a")
	if !ok || cmd == nil {
		t.Fatal("could not answer the prompt")
	}
	return m, f, m.applyInboxResponded(cmd().(InboxRespondedMsg))
}

func readWhileRedrawing(t *testing.T, m *OS, fetch tea.Cmd) tea.Cmd {
	t.Helper()
	if fetch == nil {
		t.Fatal("missing read during redraw")
	}
	retry := m.applyInboxQuestionPeek(fetch().(InboxQuestionPeekMsg))
	it, ok := m.inboxSelected()
	pk := m.inboxPanePrompt(it)
	frame := crewFrame(m)
	if !ok || directMenu(pk) || strings.Contains(frame, "Allow in this chat") || strings.Contains(frame, "Pending edit") {
		t.Fatalf("the old menu appeared during redraw\n%s", frame)
	}
	if retry == nil {
		t.Fatal("missing retry during redraw")
	}
	return m.applyInboxQuestionRetry(retry().(inboxQuestionRetryMsg))
}

func TestInboxRepeatsIdenticalPrompt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, f, fetch := answerAndReadAgain(t)
		start := time.Now()
		for range 3 {
			fetch = readWhileRedrawing(t, m, fetch)
		}
		if elapsed := time.Since(start); elapsed != 1500*time.Millisecond || fetch == nil {
			t.Fatalf("expected the last read at 1.5 seconds, got %v", elapsed)
		}
		if m.applyInboxQuestionPeek(fetch().(InboxQuestionPeekMsg)) != nil {
			t.Fatal("kept retrying the identical prompt")
		}
		frame := crewFrame(m)
		if !strings.Contains(frame, "Pending edit") || !strings.Contains(frame, "Allow in this chat") {
			t.Fatalf("the repeated prompt has no choices\n%s", frame)
		}
		if f.count("respond") != 1 {
			t.Fatal("the first answer was sent again")
		}
	})
}

func TestInboxHidesOldPromptDuringFirstSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, f, fetch := answerAndReadAgain(t)
		start := time.Now()
		for range 2 {
			fetch = readWhileRedrawing(t, m, fetch)
		}
		if elapsed := time.Since(start); elapsed != time.Second || fetch == nil {
			t.Fatalf("expected another read at one second, got %v", elapsed)
		}
		next := f.peeks[0]
		next.PromptID, next.Detail, next.Actions = "create", []string{"Create file"}, []string{"approve", "deny"}
		f.peeks[0] = next
		if m.applyInboxQuestionPeek(fetch().(InboxQuestionPeekMsg)) != nil {
			t.Fatal("retried the new prompt")
		}
		frame := crewFrame(m)
		if !strings.Contains(frame, "Create file") || !strings.Contains(frame, "Allow once") || strings.Contains(frame, "Allow in this chat") {
			t.Fatalf("expected only the new choices\n%s", frame)
		}
	})
}
