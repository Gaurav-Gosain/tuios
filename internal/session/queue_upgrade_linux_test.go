package session

import (
	"io"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

type retainedInput struct {
	codexFrames
	editor io.Writer
}

func (r retainedInput) Write(b []byte) (int, error) {
	r.codexFrames <- string(b)
	return r.editor.Write(b)
}

func TestCodexQueueRetainedAdapter(t *testing.T) {
	testRetainedCodex(t, func(h *codexQueueTest) codexAdapter { return h.currentAdapter })
}

func testRetainedCodex(t *testing.T, makeAdapter func(*codexQueueTest) codexAdapter) {
	for _, state := range []string{"busy", "draft", "unknown"} {
		t.Run(state, func(t *testing.T) {
			h := newCodexQueueTest(t)
			rp := h.p.pty.(*remotePane)
			argv := []string{"tuios", "agent-proto", "--protocol", "codex", "--", "codex", "app-server"}
			rp.fg.argv = slices.Clone(argv)
			h.connectWith(makeAdapter(h))
			rp.stream = retainedInput{h.wire, h.keys}
			const human = "human\n  界"
			if state == "draft" {
				h.feed(bracketedPasteStart + human + bracketedPasteEnd)
				h.screen.until(t, "> human↵  界")
			}
			if err := h.Report(t.Context(), "working", "", "", ""); err != nil {
				t.Fatal(err)
			}
			const body = "private\n  never submit"
			id := h.enqueue(body)
			h.d.queue.shut(time.Second)
			if state == "unknown" {
				h.d.queue.mu.Lock()
				h.d.queue.panes["pane"].entries[0].submissionUnknown = true
				h.d.queue.mu.Unlock()
			}
			if err := h.Report(t.Context(), "idle", "", "", ""); err != nil {
				t.Fatal(err)
			}
			if len(h.wire) != 0 {
				t.Fatal("original daemon typed before handoff")
			}
			for generation := 1; generation <= 2; generation++ {
				m := newsManifest(t, h.d, h.s)
				if m.Daemon.ProtocolPanes["pane"] != agentproto.ProtocolCodex || len(m.Daemon.Queue.Panes) != 1 || len(m.Daemon.Queue.Panes[0].Entries) != 1 {
					t.Fatal("manifest lost the protocol pane or its queue")
				}
				entry := m.Daemon.Queue.Panes[0].Entries[0]
				if entry.ID != id || string(entry.Text) != body || entry.SubmissionUnknown != (state == "unknown") {
					t.Fatalf("wrong serialized entry: %+v", entry)
				}
				next := newCodexQueuePane(t, m.Sessions[0].ID)
				next.d.unmarkProtocolPane("pane")
				next.p.pty = rp
				if state == "draft" {
					paintPane(t, next.p, "> human↵  界")
				}
				if state == "busy" {
					paintPane(t, next.p, "> \x1b[2mworking, Ctrl+C cancels\x1b[0m")
				}
				next.d.queue.restore(m.Daemon.Queue)
				next.d.restoreWindowRecords(m.Daemon)
				next.s.adoptState(m.Sessions[0].State, m.Sessions[0])
				h.d, h.s, h.p = next.d, next.s, next.p
				info, ok := h.d.foregroundResolver(h.s)(h.p.ID)
				if !ok || info.pid != 73 || !slices.Equal(info.argv, argv) || h.d.paneProtocol("pane") != agentproto.ProtocolCodex {
					t.Fatalf("lost retained adapter: %+v", info)
				}
				h.d.deliverQueued("pane")
				q := &h.d.queue
				q.mu.Lock()
				pq := q.panes["pane"]
				if pq == nil || len(pq.entries) != 1 {
					q.mu.Unlock()
					t.Fatal("upgrade lost the queued prompt")
				}
				head := pq.entries[0]
				exact := head.id == id && head.text == body && head.delivery == nil && head.submitted == 0
				status, wait, asks, unknown := head.state, head.waits, head.asks, head.submissionUnknown
				q.mu.Unlock()
				if !exact {
					t.Fatal("upgrade changed the queue entry")
				}
				if state == "unknown" {
					if !unknown || status != queueAsks || asks != asksTyped {
						t.Fatalf("unknown submission became %s %q", status, asks)
					}
				} else if status != queueWaiting {
					t.Fatalf("expected editor hold, got %s %q", status, wait)
				}
				h.d.resumeQueues()
				q.shut(time.Second)
				p, ok := q.sent.get(id)
				if !ok || p.At != 0 || p.Took || p.Position.Ticket != "" || len(h.wire) != 0 || h.p.typedSeq.Load() != 0 {
					t.Fatalf("queued input reached the retained adapter: %+v", p)
				}
				t.Logf("manifest v%d generation=%d id=%s pid=%d state=%s unknown=%t writes=0", m.Header.Version, generation, id, info.pid, status, unknown)
			}
			var want []codexStart
			if state == "draft" {
				h.feed(" kept\r")
				h.accept(h.request("turn/start", human+" kept"), "human")
				h.send(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "local", "turn": map[string]string{"id": "human", "status": "completed"}}})
				h.states.until(t, "done")
				want = append(want, codexStart{0, 3, human + " kept", "human"})
			} else {
				h.feed("probe")
				h.screen.until(t, "> probe")
			}
			if h.d.queue.count("pane") != 1 || h.d.promptAnswer(h.s, id, "").Prompt.Taken {
				t.Fatal("ordinary input took a queued ID")
			}
			if err := matchCodexStarts(shutdownStarts(t, h), want...); err != nil {
				t.Fatal(err)
			}
			if len(h.wire) != 0 {
				t.Fatal("private frame reached the retained adapter during shutdown")
			}
		})
	}
}
