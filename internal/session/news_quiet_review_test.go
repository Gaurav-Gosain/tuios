package session

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestNewsQuietRemoteLimit(t *testing.T) {
	for _, mode := range []string{"full outbox", "superseded before send", "unchanged"} {
		t.Run(mode, func(t *testing.T) {
			d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
			d.SetAgentNews("root")
			o := d.outbox
			if !o.pause() {
				t.Fatal("cannot pause the outbox")
			}
			s, root, id := twoWindowSession(t, d, "crew")
			if err := s.mutateState(func(st *SessionState) error {
				i, err := findWindowStateIndex(st.Windows, id)
				if err != nil {
					return err
				}
				st.Windows[i].LinkLead = &LinkLead{Machine: "home", Session: "leads", Window: root}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if mode == "full outbox" {
				o.mu.Lock()
				for i := range outboxMaxPerHost {
					o.entries = append(o.entries, outboxEntry{ID: uint64(i + 1), Host: "home"})
				}
				o.nextID = outboxMaxPerHost
				o.mu.Unlock()
			}
			limit := func() {
				t.Helper()
				newsState(t, s, id, AgentStateWorking, "")
				newsState(t, s, id, AgentStateLimitReached, "resets 9am")
				d.flushAgentEnds()
			}
			count := func() int {
				o.mu.Lock()
				entries := slices.Clone(o.entries)
				o.mu.Unlock()
				total := 0
				for _, e := range entries {
					if e.To == root && e.News != nil {
						total += strings.Count(newsPreview(d, e), "9am")
					}
				}
				return total
			}
			limit()
			if mode == "full outbox" {
				if len(d.ends.waiting()) == 0 {
					t.Fatal("the full outbox did not leave the limit pending")
				}
				o.mu.Lock()
				o.entries = nil
				o.mu.Unlock()
			} else {
				if n := count(); n != 1 {
					t.Fatalf("got %d warnings before the retry, want one", n)
				}
				if mode == "superseded before send" {
					limit()
				}
			}
			d.flushAgentEnds()
			d.flushAgentEnds()
			o.file.wait()
			if n := count(); n != 1 {
				t.Errorf("got %d current warnings for 9am, want one", n)
			}
		})
	}
}

func TestNewsQuietLateDeparture(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var table agentEndTable
		lead := newsLead{ref: PaneRef{Window: "lead"}}
		var separate, combined int
		table.tell = func(l newsLead, alarm uint64) {
			b, _ := table.take(l.key(), alarm)
			if b == nil || b.newsAt("worker") < 0 {
				return
			}
			if slices.ContainsFunc(b.ends, func(e agentEnd) bool { return e.window == "worker" }) {
				combined++
			} else {
				separate++
			}
		}
		table.add(lead, time.Now(), nil, childNews{window: "other", finished: true})
		time.Sleep(12 * time.Second)
		table.add(lead, time.Now(), nil, childNews{window: "worker", gone: "it left the pane"})
		time.Sleep(time.Second)
		table.add(lead, time.Now(), []agentEnd{{window: "worker", why: "it was killed"}}, childNews{})
		time.Sleep(newsLongest + time.Second)
		synctest.Wait()
		if separate != 0 || combined != 1 {
			t.Fatalf("got %d departures alone and %d with a reason, want only one with a reason", separate, combined)
		}
	})
}

func TestNewsQuietDifferentPrompt(t *testing.T) {
	var table childWaitTable
	lead := PaneRef{Window: "lead"}
	for _, key := range []string{"approval\x00Approve the command?", "auth\x00Sign in"} {
		p := childPrompt{key: key}
		if !table.tell("w", p, lead) {
			t.Errorf("the lead missed %q", key)
		}
		if table.tell("w", p, lead) {
			t.Errorf("the lead heard twice about %q", key)
		}
	}
}
