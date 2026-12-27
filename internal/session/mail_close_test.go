package session

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUnreadMailOnClose(t *testing.T) {
	for _, mode := range []string{"three", "pair", "ab", "ba", "200", "kill-session", "stop", "upgrade-before", "upgrade-pending", "upgrade-after"} {
		t.Run(mode, func(t *testing.T) {
			d, sp, x, y, z := mailFixture(t, "read", "write", "mail")
			a, b := d.manager.GetSession("a"), d.manager.GetSession("b")
			add := func(s *Session, name string) string {
				w, err := s.AddDaemonWindow(name, nil)
				if err != nil {
					t.Fatal(err)
				}
				return w.ID
			}
			add(b, "spare")
			d.setApprovalPeer(nil)
			send := func(s *Session, from, to string) uint64 {
				m, ok := d.sendMail(s, AgentMessage{Kind: agentMsgDirect, From: from, FromProven: true, To: to, Text: "private"})
				if !ok {
					t.Fatal("send failed")
				}
				return m.ID
			}
			closeAll := func(s *Session, ids ...string) {
				var group sync.WaitGroup
				start := make(chan struct{})
				for _, id := range ids {
					group.Go(func() {
						<-start
						if _, err := s.CloseDaemonWindow(id, "fixture"); err != nil {
							t.Error(err)
						}
					})
				}
				close(start)
				group.Wait()
			}
			notices := func(s *Session, from string) []string {
				var out []string
				for _, m := range d.agents.handoffState().Boxes[s.Name()].Msgs {
					if m.From == taskByDaemon && m.To == from {
						out = append(out, m.Text)
					}
				}
				return out
			}
			check := func(s *Session, from string, to ...string) {
				eventually(t, "one notice for each target", 2*time.Second, func() bool { return len(notices(s, from)) >= len(to) })
				ns := notices(s, from)
				if len(ns) != len(to) {
					t.Fatal(ns)
				}
				for _, id := range to {
					if strings.Count(strings.Join(ns, " "), shortWindowID(id)) != 1 {
						t.Fatal(ns)
					}
				}
			}
			upgrade := func() {
				t.Helper()
				if !d.agents.waitForCloses(2 * time.Second) {
					t.Fatal("pending close did not finish")
				}
				mail, _ := d.snapshotMail()
				var restored handoffMail
				roundTripJSON(t, mail, &restored)
				d.agents.restore(restored, nil)
			}
			checkClosed := func() {
				t.Helper()
				before := d.agents.closedInboxAt(b.ID, z)
				upgrade()
				if before.IsZero() || !d.agents.closedInboxAt(b.ID, z).Equal(before) {
					t.Fatal("missing close time after handoff")
				}
				if _, ok := d.agents.send(b.ID, AgentMessage{Kind: agentMsgDirect, To: z, Text: "late"}); ok {
					t.Fatal("accepted late mail")
				}
				d.closeMailInbox(b.ID, z, "z")
				if !d.agents.waitForCloses(2 * time.Second) {
					t.Fatal("duplicate close did not finish")
				}
				check(a, x, z)
			}
			switch mode {
			case "three":
				ids := []string{y, add(a, "c"), add(a, "d")}
				for _, id := range ids {
					send(a, x, id)
				}
				closeAll(a, ids...)
				check(a, x, ids...)
			case "pair":
				add(a, "spare")
				send(a, x, y)
				send(a, y, x)
				closeAll(a, x, y)
			case "ab", "ba":
				if mode == "ba" {
					a, b, x, z = b, a, z, x
				}
				send(b, x, z)
				closeAll(b, z)
				check(a, x, z)
			case "200":
				ids := make([]string, 200)
				for i := range ids {
					ids[i] = fmt.Sprint("#", send(a, x, y))
				}
				closeAll(a, y)
				check(a, x, y)
				if !strings.Contains(notices(a, x)[0], strings.Join(ids, ", ")) {
					t.Fatal("lost IDs")
				}
			case "kill-session":
				send(b, x, z)
				result(t, callP(dialVerb(t, sp), t, "kill-session", map[string]any{"session": "b"}))
				if d.manager.GetSession("b") != nil {
					t.Error("session remains")
				}
				if !d.agents.waitForCloses(2 * time.Second) {
					t.Fatal("close blocked after session removal")
				}
			case "stop":
				send(b, x, z)
				d.Stop()
			case "upgrade-before":
				send(b, x, z)
				upgrade()
				closeAll(b, z)
				check(a, x, z)
			case "upgrade-pending":
				send(b, x, z)
				a.stateMu.Lock()
				d.closeMailInbox(b.ID, z, "z")
				m, _ := d.snapshotMail()
				clean := d.mailUnchanged(m.NextID) || d.agents.waitForCloses(time.Millisecond)
				a.unlockState()
				checkClosed()
				if d.mailUnchanged(m.NextID) {
					t.Fatal("accepted snapshot from before delivery")
				}
				if clean {
					t.Errorf("upgrade gate accepted %d before notice %d", m.NextID, d.agents.highestID())
				}
			case "upgrade-after":
				send(b, x, z)
				closeAll(b, z)
				check(a, x, z)
				checkClosed()
			}
		})
	}
}
