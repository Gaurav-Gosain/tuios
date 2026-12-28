package session

import (
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestQueueHistoryDisplacedAnswer(t *testing.T) {
	for _, mode := range []string{"control", "stalled"} {
		t.Run(mode, func(t *testing.T) {
			h := newCodexQueueTest(t)
			h.connect()
			quiet, traffic := historyPane(h, 1), historyPane(h, 2)
			head := historyStart(h, "delayed")
			var stop <-chan struct{}
			if mode == "stalled" {
				stop = historyStall(h, head)
			} else {
				h.accept(head.req, head.id)
				historyFinish(h, head)
				eventually(t, "retire first prompt", time.Second, func() bool { return h.d.queue.count(head.window) == 0 })
			}
			c := historyStart(quiet, "quiet question")
			quiet.accept(c.req, c.id)
			historyFinish(quiet, c)
			want := []codexStart{{0, 3, head.body, head.id}, {1, 3, c.body, c.id}}
			check := func(phase string) string {
				result, err := h.d.verbReadAgent(nil, mustJSON(map[string]string{"session": h.s.Name(), "window": c.window, "turn": c.ticket}))
				if err != nil {
					t.Fatal(err)
				}
				turns := result.(*ReadAgentResult).Turns
				if len(turns) != 1 || turns[0].Key != c.ticket || turns[0].Answer != "answer "+c.id || turns[0].End != transcriptview.EndAnswered {
					t.Fatalf("lost quiet answer: %+v", turns)
				}
				status := historyLookup(h, c)
				t.Logf("phase=%s quiet=%s by_id=%s by_turn=%s answer=%q head=%s", phase, c.id, status, turns[0].End, turns[0].Answer, historyLookup(h, head))
				return status
			}
			for i := 1; i <= 255; i++ {
				fresh := historyStart(traffic, fmt.Sprintf("traffic-%03d", i))
				traffic.accept(fresh.req, fresh.id)
				historyFinish(traffic, fresh)
				want = append(want, codexStart{2, i + 2, fresh.body, fresh.id})
				if i == 254 && check("before") != PromptAnswerAnswered {
					t.Fatal("the answer was not available before displacement")
				}
			}
			after := check("after")
			if mode == "stalled" {
				h.accept(head.req, head.id)
				nextCodexEvent(t, stop)
				historyFinish(h, head)
				h.requireSingleHistoryTurn(head)
			}
			final := check("settled")
			quiet.shutdown()
			traffic.shutdown()
			if err := matchCodexStarts(shutdownStarts(t, h, quiet, traffic), want...); err != nil {
				t.Fatal(err)
			}
			if len(h.wire)+len(quiet.wire)+len(traffic.wire) != 0 {
				t.Fatal("extra input")
			}
			t.Logf("heads=1 later=256 exact_starts=%d exact_answers=%d replay=0", len(want), len(want))
			if after != PromptAnswerAnswered || final != PromptAnswerAnswered {
				t.Error("the first of the last 256 prompts lost its answer by ID")
			}
		})
	}
}
