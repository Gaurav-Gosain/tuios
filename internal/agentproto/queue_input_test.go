package agentproto

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestQueueInputRequiresIntactDraft(t *testing.T) {
	body := "same prefix\n    λ\n" + strings.Repeat("word ", 900)
	ticket, stage := QueueInput(body)
	submit := QueueSubmit(ticket, false)
	for _, kind := range []string{"busy", "own", "waiting", "permission", "earlier edit", "same edit", "prefix", "indent", "thread", "expired", "cancel", "running then idle", "partial stage", "partial submit", "wrong token"} {
		t.Run(kind, func(t *testing.T) {
			s := &Session{ready: true, conversation: "thread", Agent: &Codex{}, Out: io.Discard, r: newRenderer(), Now: time.Now}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var parser keyParser
			turns := make(chan turnResult, 2)
			feed := func(data []byte) {
				for _, k := range parser.feed(data) {
					s.onKey(ctx, k, turns)
				}
			}
			switch kind {
			case "busy":
				s.work = workTurn
			case "own":
				s.work = workOwn
			case "earlier edit":
				s.buf = []rune(body)
			case "permission":
				s.perms = []*Permission{{}}
			}
			switch kind {
			case "prefix":
				feed([]byte(strings.Replace(string(stage), "λ", "Λ", 1)))
			case "indent":
				feed([]byte(strings.Replace(string(stage), "    ", "  ", 1)))
			case "partial stage":
				feed(stage[:len(stage)-9])
			default:
				feed(stage)
			}
			s.work = workNone
			switch kind {
			case "waiting":
				s.waiting = true
			case "cancel":
				cancel()
			case "same edit":
				feed([]byte(pasteStart + body + pasteEnd + "\x15"))
			case "expired":
				s.draft.until = time.Now().Add(-time.Second)
			case "thread":
				s.conversation = "other"
			case "running then idle":
				s.onEvent(AgentState{State: "running"})
				s.onEvent(AgentState{State: "idle"})
			case "wrong token":
				feed(QueueSubmit("other", false))
			}
			if kind == "partial submit" {
				feed(submit[:len(submit)-1])
			} else {
				feed(submit)
			}
			if s.work != workNone || len(turns) != 0 {
				t.Fatal("submitted an unproved draft")
			}
			if kind == "earlier edit" && string(s.buf) != body || kind == "permission" && len(s.perms) != 1 {
				t.Fatal("changed human input")
			}
		})
	}
	if _, frame := QueueInput(strings.Repeat("x", maxPaste)); frame != nil {
		t.Fatal("oversize body would truncate")
	}
}

func TestQueueInputRecheckOnlyBeforeAcceptance(t *testing.T) {
	c, p, _ := startCodex(t)
	s := &Session{ready: true, conversation: "th-1", Agent: c, Out: io.Discard, r: newRenderer()}
	turns := make(chan turnResult, 2)
	var parser keyParser
	feed := func(data []byte) {
		for _, k := range parser.feed(data) {
			s.onKey(t.Context(), k, turns)
		}
	}
	token, frame := QueueInput("one")
	feed(frame)
	feed(QueueSubmit(token, true))
	if s.draft == nil || s.work != workNone {
		t.Fatal("check lost or submitted the draft")
	}
	feed(QueueSubmit(token, false))
	start := p.expect("turn/start")
	feed(QueueSubmit(token, false))
	if s.draft != nil {
		t.Fatal("accepted draft retained")
	}
	p.respond(start, map[string]any{"turn": map[string]any{"id": "t1", "status": "inProgress"}})
	notify(p, "turn/completed", map[string]any{"threadId": "th-1", "turn": map[string]any{"id": "t1", "status": "completed"}})
	r := <-turns
	if r.unconfirmed || r.err != nil {
		t.Fatal(r)
	}
	s.endTurn(r)
	feed(QueueSubmit(token, true))
	feed(QueueSubmit(token, false))
	if s.work != workNone || s.draft != nil {
		t.Fatal("replayed an accepted draft")
	}
}

func TestQueueInputNoTurnID(t *testing.T) {
	c, p, _ := startCodex(t)
	s := &Session{ready: true, conversation: "th-1", Agent: c, Out: io.Discard, r: newRenderer()}
	turns := make(chan turnResult, 2)
	ticket, body := QueueInput("one")
	var parser keyParser
	for _, k := range parser.feed(append(body, QueueSubmit(ticket, false)...)) {
		s.onKey(t.Context(), k, turns)
	}
	p.respond(p.expect("turn/start"), map[string]any{"turn": map[string]any{}})
	if r := <-turns; !r.unconfirmed || r.err == nil {
		t.Fatal(r)
	}
}

func TestQueueInputReadyInsidePaste(t *testing.T) {
	a := newFakeAgent()
	s := &Session{ready: true, work: workTurn, Agent: a, Out: io.Discard, r: newRenderer()}
	var parser keyParser
	turns := make(chan turnResult, 1)
	feed := func(frame string) {
		for _, k := range parser.feed([]byte(frame)) {
			s.onKey(t.Context(), k, turns)
		}
	}
	feed(pasteStart + "same\n  ")
	if len(s.buf) != 0 || len(a.prompts) != 0 {
		t.Fatal("partial paste reached editor")
	}
	s.endTurn(turnResult{res: TurnResult{Stop: StopFinished}})
	feed("界" + pasteEnd + "\r")
	if got := <-a.prompts; got != "same\n  界" {
		t.Fatal(got)
	}
	a.ends <- TurnResult{Stop: StopFinished}
	s.endTurn(<-turns)
	if len(a.prompts) != 0 || len(s.buf) != 0 {
		t.Fatal("duplicate or leftover text")
	}
}

func TestQueueBusyEditorNeverReceivesInput(t *testing.T) {
	for _, phase := range []workPhase{workTurn, workOwn} {
		for _, draft := range []string{"", "keep my draft"} {
			s := &Session{work: phase, buf: []rune(draft), ready: true, conversation: "thread", Agent: &Codex{}, Out: io.Discard, r: newRenderer()}
			parser := keyParser{codex: true}
			turns := make(chan turnResult, 2)
			for _, text := range []string{"first\n  界", "second\n  café"} {
				ticket, stage := QueueInput(text)
				for _, frame := range [][]byte{stage, QueueSubmit(ticket, true), QueueSubmit(ticket, false)} {
					for _, b := range frame {
						for _, key := range parser.feed([]byte{b}) {
							s.onKey(t.Context(), key, turns)
						}
						if string(s.buf) != draft || s.draft != nil || s.work != phase || s.queued != "" || len(turns) != 0 {
							t.Fatal("busy adapter modified the editor or admitted the prompt")
						}
					}
				}
			}
			t.Logf("phase=%d initial draft=%q final draft=%q staged=%t", phase, draft, string(s.buf), s.draft != nil)
		}
	}
}
