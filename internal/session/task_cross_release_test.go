package session

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"runtime/pprof"
	"sync"
	"testing"
	"time"
)

func callWithin(t *testing.T, sp string, within time.Duration, verb string, params map[string]any) (map[string]any, bool) {
	t.Helper()
	conn, err := net.DialTimeout("unix", sp, 3*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	line := `{"id":1,"verb":"` + verb + `","params":` + jsonParams(params) + `}`
	_ = conn.SetDeadline(time.Now().Add(within))
	if _, err := conn.Write([]byte(line + "\n")); err != nil {
		t.Fatalf("write %s: %v", verb, err)
	}
	raw, err := bufio.NewReaderSize(conn, 1<<20).ReadBytes('\n')
	if err != nil {
		return nil, false
	}
	var resp map[string]any
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode %s answer %q: %v", verb, raw, err)
	}
	return resp, true
}

const crossCardProject = "https://example.com/acme/api.git"

func mustWithin(t *testing.T, sp, verb string, params map[string]any) map[string]any {
	t.Helper()
	resp, ok := callWithin(t, sp, 20*time.Second*testDeadlineScale, verb, params)
	if !ok {
		_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
		t.Fatalf("%s %v did not answer: the daemon hangs", verb, params)
	}
	return result(t, resp)
}

// TestClosingAPaneThatMovedToItsCardsSessionAnswers closes a pane that took a
// card of another session's board and then moved to that session.
//
// The pane's close is announced while its session's state lock is held, and
// the announcement releases the cards the pane holds on other boards. The
// record of this pane's card still named the board's session, which is now the
// pane's own, so the release took the same lock again and the session stopped
// answering for good.
//
// NEGATIVE CONTROL: with releaseRemoteHolds called from the event sink while
// the closing session's stateMu is held, close-window never answers.
func TestClosingAPaneThatMovedToItsCardsSessionAnswers(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, mover, _ := twoWindowSession(t, d, "panes")
	makeSessionWithWindow(t, d, "board")
	added := mustWithin(t, sp, "add-task", map[string]any{"session": "board", "title": "one", "project": crossCardProject})
	card, _ := added["id"].(string)
	claimed := mustWithin(t, sp, "claim-task", map[string]any{"session": "board", "id": card, "window": mover})
	if holderWindow(claimed) != mover {
		t.Fatalf("claim = %v, want the card held by %s", claimed, mover)
	}
	mustWithin(t, sp, "move-window", map[string]any{"session": "panes", "window": mover, "to_session": "board"})
	mustWithin(t, sp, "close-window", map[string]any{"session": "board", "window": mover})
	row := mustWithin(t, sp, "get-task", map[string]any{"session": "board", "id": card})
	if row["holder"] != nil {
		t.Fatalf("the card is still held after its pane closed: %v", row)
	}
}

// TestClosingTwoPanesThatHoldEachOthersCardsAnswers closes, at the same time,
// a pane of session a that holds a card of session b and a pane of session b
// that holds a card of session a.
//
// Each close released the other session's card while it held its own
// session's state lock, so the two closes took the two locks in opposite
// orders and both sessions stopped answering.
//
// NEGATIVE CONTROL: with releaseRemoteHolds called from the event sink while
// the closing session's stateMu is held, a round hangs within the first few
// hundred.
func TestClosingTwoPanesThatHoldEachOthersCardsAnswers(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "a")
	makeSessionWithWindow(t, d, "b")
	rounds := 150
	if testing.Short() {
		rounds = 20
	}
	for round := range rounds {
		ids := map[string]string{}
		for _, name := range []string{"a", "b"} {
			win := mustWithin(t, sp, "new-window", map[string]any{"session": name, "focus": false})
			ids[name], _ = win["window_id"].(string)
			if ids[name] == "" {
				t.Fatalf("new-window answered %v, want a window id", win)
			}
		}
		cards := map[string]string{}
		for _, name := range []string{"a", "b"} {
			added := mustWithin(t, sp, "add-task", map[string]any{"session": name, "title": "card", "project": crossCardProject})
			cards[name], _ = added["id"].(string)
		}
		mustWithin(t, sp, "claim-task", map[string]any{"session": "b", "id": cards["b"], "window": ids["a"]})
		mustWithin(t, sp, "claim-task", map[string]any{"session": "a", "id": cards["a"], "window": ids["b"]})

		var wg sync.WaitGroup
		hung := make([]bool, 2)
		for i, name := range []string{"a", "b"} {
			wg.Go(func() {
				_, ok := callWithin(t, sp, 20*time.Second*testDeadlineScale, "close-window", map[string]any{"session": name, "window": ids[name]})
				hung[i] = !ok
			})
		}
		wg.Wait()
		if hung[0] || hung[1] {
			_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
			t.Fatalf("round %d: close-window did not answer (a hung: %v, b hung: %v): the two closes hold each other's session", round, hung[0], hung[1])
		}
		for _, name := range []string{"a", "b"} {
			mustWithin(t, sp, "remove-task", map[string]any{"session": name, "id": cards[name]})
		}
	}
}

func TestDeleteWorkerSessionReleasesCard(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, pane, _ := twoWindowSession(t, d, "workers")
	makeSessionWithWindow(t, d, "board")
	added := mustWithin(t, sp, "add-task", map[string]any{"session": "board", "project": crossCardProject, "title": "build"})
	claim := mustWithin(t, sp, "claim-task", map[string]any{"session": "board", "id": added["id"], "window": pane})
	if holderWindow(claim) != pane {
		t.Fatal("The worker did not claim the card")
	}
	mustWithin(t, sp, "kill-session", map[string]any{"session": "workers"})
	row := mustWithin(t, sp, "get-task", map[string]any{"session": "board", "id": added["id"]})
	if row["holder"] != nil {
		t.Fatalf("The deleted session still holds the card. Got %v", row)
	}
}

func TestDeleteSessionReleasesNamedHold(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, pane, _ := twoWindowSession(t, d, "workers")
	makeSessionWithWindow(t, d, "other")
	d.restoreHolds([]handoffHold{{Name: "build", Window: pane, TakenAt: time.Now().UnixNano(), Reason: "build"}})
	if _, held := d.holds.get("build"); !held {
		t.Fatal("The pane must hold build before the session closes")
	}
	mustWithin(t, sp, "kill-session", map[string]any{"session": "workers"})
	eventually(t, "the deleted session releases its hold", 2*time.Second, func() bool {
		_, held := d.holds.get("build")
		return !held
	})
}
