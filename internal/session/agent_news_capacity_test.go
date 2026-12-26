package session

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestNewsSixtyUrgent(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	s := makeSessionWithWindow(t, d, "crew")
	l := newsLead{ref: PaneRef{Session: s.Name(), Window: s.GetState().Windows[0].ID}}
	now := time.Now()
	ids := make([]string, 60)
	if err := s.mutateState(func(st *SessionState) error {
		for i := range ids {
			ids[i] = fmt.Sprintf("ab%06d-0000-4000-8000-000000000000", i)
			st.Windows = append(st.Windows, WindowState{ID: ids[i], Workspace: 1, StartedBy: &l.ref, AgentLink: &AgentLink{Root: l.ref, Depth: 1}, AgentHarness: "claude-code", AgentState: AgentStateErrored, AgentStateAt: now.UnixNano(), AgentMessage: fmt.Sprintf("failure-%02d", i)})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		d.ends.add(l, now, nil, childNews{window: id, session: s.Name(), at: now.UnixNano()})
	}
	d.flushAgentEnds()
	var body string
	for _, m := range d.agents.unreadFor(s.ID, l.ref.Window) {
		body += m.Text + "\n"
	}
	var missing []string
	for i := range ids {
		token := fmt.Sprintf("failure-%02d", i)
		if strings.Count(body, token) != 1 {
			missing = append(missing, token)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("Each failure must reach the lead once. Check %v", missing)
	}
}

func TestNewsUrgentBatches(t *testing.T) {
	for _, read := range []string{"first", "second", "both", "exit"} {
		t.Run(read, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := clockMailPane(t)
				w := &p.d.mailWake
				w.mu.Lock()
				w.recent = map[string]time.Time{p.window: time.Now()}
				w.mu.Unlock()
				lead := newsLead{ref: PaneRef{Session: p.sess.Name(), Window: p.window}}
				lines := make([]newsLine, 2*newsLinesMax+1)
				for i := range lines {
					lines[i] = newsLine{name: "worker", text: "finished its turn.", finished: true}
				}
				var ends []agentEnd
				if read == "exit" {
					ends = []agentEnd{{name: "worker", why: "the process exited"}}
					lines = lines[1:]
				} else {
					for i := 0; i <= newsLinesMax; i++ {
						lines[i] = newsLine{name: "worker", text: "stopped on an error."}
					}
				}
				p.d.mailLocalNews(lead, lines, ends, time.Now())
				mail := p.d.agents.unreadFor(p.sess.ID, p.window)
				if len(mail) != 3 {
					t.Fatalf("Got %d messages. Want three.", len(mail))
				}
				for i, m := range mail[:2] {
					if read == "both" || read == "first" && i == 0 || read == "second" && i == 1 {
						if r := p.d.agents.collect(p.sess.ID, readQuery{inbox: p.window, unreadOnly: true, thread: m.ID}); r.MarkedRead != 1 {
							t.Fatalf("Cannot read message %d.", m.ID)
						}
					}
				}
				time.Sleep(childWaitGap)
				synctest.Wait()
				if read == "both" {
					if n := p.d.queue.count(p.window); n != 0 {
						t.Fatalf("The routine finish queued %d early wakes.", n)
					}
					time.Sleep(mailWakeGap - childWaitGap)
					synctest.Wait()
				}
				p.queuedWake(t)
			})
		})
	}
}
