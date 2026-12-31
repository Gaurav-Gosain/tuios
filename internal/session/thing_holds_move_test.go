package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type mover struct {
	t  *testing.T
	sp string
}

func (m mover) call(verb string, params map[string]any) map[string]any {
	m.t.Helper()
	return callVerb(m.t, dialVerb(m.t, m.sp), verb, params)
}

func (m mover) move(params map[string]any) (state, code, why string) {
	m.t.Helper()
	params["move"], params["conflict"] = true, "replace"
	id, _ := result(m.t, m.call("transfer-start", params))["id"].(string)
	waitFor(m.t, "the move ends", func() bool {
		row := result(m.t, m.call("transfer-list", map[string]any{"id": id}))["transfers"].([]any)[0].(map[string]any)
		state, _ = row["state"].(string)
		code, _ = row["code"].(string)
		why, _ = row["error"].(string)
		return transferEnded(state)
	})
	return state, code, why
}

func putFile(t *testing.T, path string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte("work"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustBe(t *testing.T, there bool, path string) {
	t.Helper()
	if _, err := os.Stat(path); (err == nil) != there {
		t.Errorf("ASSERTION: %s is there: %v, want %v", path, err == nil, there)
	}
}

func mustNameBoth(t *testing.T, why string) {
	t.Helper()
	if !strings.HasPrefix(why, "The source is held by pane pane-one on laptop and the target is held by pane pane-two on laptop.") {
		t.Errorf("ASSERTION: the refusal does not name both holders: %q", why)
	}
}

// TestAFileLeavesAHeldPlaceOnlyUnderTheHold removes, trashes and moves files
// of a held checkout, and moves files into it. Each call needs the pass of the
// hold. No pass lets a move go from one hold to another, and that refusal
// names both holders. A refused move copies nothing.
//
// Negative control: with heldAgainst cut from verbFileRemove, heldMove from
// verbFileRename or checkMoveHolds from attempt, its part fails.
func TestAFileLeavesAHeldPlaceOnlyUnderTheHold(t *testing.T) {
	_, sp := startTestDaemon(t)
	m := mover{t, sp}
	a, b, free := makeCheckout(t), makeCheckout(t), t.TempDir()
	thingCaller{t, sp, "pane-one"}.mustHold("request-01", "checkout:"+a)
	thingCaller{t, sp, "pane-two"}.mustHold("request-02", "checkout:"+b)
	held, open := putFile(t, filepath.Join(a, "held")), putFile(t, filepath.Join(free, "open"))
	inA, inB, out := filepath.Join(a, "new"), filepath.Join(b, "new"), filepath.Join(free, "new")

	for _, pass := range []string{"", "request-02"} {
		mustRefuse(t, m.call("file-remove", map[string]any{"path": held, "hold": pass}), ErrVerbHeld, "a file left a held checkout by file-remove")
		mustRefuse(t, m.call("file-remove", map[string]any{"path": a, "recursive": true, "hold": pass}), ErrVerbHeld, "a held checkout was removed")
		mustRefuse(t, m.call("file-rename", map[string]any{"from": held, "to": out, "hold": pass}), ErrVerbHeld, "a file left a held checkout by file-rename")
		mustRefuse(t, m.call("file-rename", map[string]any{"from": open, "to": inA, "hold": pass}), ErrVerbHeld, "a file went into a held checkout by file-rename")
		if state, code, _ := m.move(map[string]any{"src": Endpoint{Path: held}, "dst": Endpoint{Path: out}, "hold": pass}); state != transferFailed || code != ErrVerbHeld {
			t.Errorf("ASSERTION: a move out of a held checkout is %s (%s)", state, code)
		}
	}
	mustRefuse(t, m.call("file-untrash", map[string]any{"file": open, "to": inA}), ErrVerbHeld, "a file went into a held checkout from the trash")
	mustRefuse(t, m.call("file-remove", map[string]any{"path": open, "hold": "request-09"}), ErrVerbStaleHold, "a file was removed under a hold that ended")

	for _, pass := range []string{"", "request-01", "request-02"} {
		resp := m.call("file-rename", map[string]any{"from": held, "to": inB, "hold": pass})
		mustRefuse(t, resp, ErrVerbHeld, "a file went from one hold to another")
		why, _ := resp["error"].(map[string]any)["message"].(string)
		mustNameBoth(t, why)
		_, code, why := m.move(map[string]any{"src": Endpoint{Path: held}, "dst": Endpoint{Path: inB}, "hold": pass})
		if code != ErrVerbHeld {
			t.Errorf("ASSERTION: a move between two holds ended with %q", code)
		}
		mustNameBoth(t, why)
	}
	mustBe(t, true, held)
	mustBe(t, true, open)
	for _, path := range []string{inA, inB, out} {
		mustBe(t, false, path)
	}

	result(t, m.call("file-rename", map[string]any{"from": held, "to": inA, "hold": "request-01"}))
	if state, _, why := m.move(map[string]any{"src": Endpoint{Path: inA}, "dst": Endpoint{Path: out}, "hold": "request-01"}); state != transferDone {
		t.Errorf("ASSERTION: a move under its hold is %s: %s", state, why)
	}
	mustBe(t, false, inA)
	mustBe(t, true, out)
	result(t, m.call("file-remove", map[string]any{"path": filepath.Join(a, "src"), "recursive": true, "hold": "request-01"}))
	result(t, m.call("file-remove", map[string]any{"path": out}))
}

// TestAMoveToAnotherMachineRespectsBothHomes: the source is held here and the
// target on build. Each daemon knows one of the two holds. The move is refused
// with both names before it copies a byte. When the hold on build ends, the
// move works with the pass of the source, and build never sees that pass.
//
// Negative control: with the hold of file-stat cut, the copy starts and the
// message names one holder.
func TestAMoveToAnotherMachineRespectsBothHomes(t *testing.T) {
	hub, far := startHubAndFar(t)
	waitForHostUp(t, hub, "build")
	sp, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	m := mover{t, sp}
	a, b := makeCheckout(t), makeCheckout(t)
	there := thingCaller{t, far.socket, "pane-two"}
	thingCaller{t, sp, "pane-one"}.mustHold("request-01", "checkout:"+a)
	n := there.mustHold("request-02", "checkout:"+b)
	src, dst := putFile(t, filepath.Join(a, "held")), filepath.Join(b, "new")
	send := func(pass string) (string, string, string) {
		return m.move(map[string]any{"src": Endpoint{Path: src}, "dst": Endpoint{Host: "build", Path: dst}, "src_hold": pass})
	}

	_, code, why := send("request-01")
	if code != ErrVerbHeld {
		t.Errorf("ASSERTION: a move between two holds ended with %q", code)
	}
	mustNameBoth(t, why)
	result(t, there.release("request-02", n))
	if state, code, _ := send(""); state != transferFailed || code != ErrVerbHeld {
		t.Errorf("ASSERTION: a move out of a held checkout is %s (%s)", state, code)
	}
	mustBe(t, true, src)
	mustBe(t, false, dst)
	if state, _, why := send("request-01"); state != transferDone {
		t.Errorf("ASSERTION: a move under the hold of its source is %s: %s", state, why)
	}
	mustBe(t, false, src)
	mustBe(t, true, dst)

	if state, code, _ := m.move(map[string]any{"src": Endpoint{Host: "build", Path: dst}, "dst": Endpoint{Path: src}}); state != transferFailed || code != ErrVerbHeld {
		t.Errorf("ASSERTION: a move into a held checkout is %s (%s)", state, code)
	}
	there.mustHold("request-03", "checkout:"+b)
	_, _, why = m.move(map[string]any{"src": Endpoint{Host: "build", Path: dst}, "dst": Endpoint{Path: src}, "hold": "request-01"})
	if !strings.HasPrefix(why, "The source is held by pane pane-two on laptop and the target is held by pane pane-one on laptop.") {
		t.Errorf("ASSERTION: the refusal of a move from build does not name both holders: %q", why)
	}
	mustBe(t, true, dst)
}

// TestAHoldTakenDuringAMoveKeepsTheSource: another caller takes the source
// while the bytes go. The copy ends, the source stays, and the row says so.
//
// Negative control: with heldAgainst cut from fileEnd.remove, the source is
// removed under the holder.
func TestAHoldTakenDuringAMoveKeepsTheSource(t *testing.T) {
	_, sp := startTestDaemon(t)
	m := mover{t, sp}
	a, out := makeCheckout(t), filepath.Join(t.TempDir(), "new")
	src := filepath.Join(a, "big")
	if err := os.WriteFile(src, make([]byte, 3<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	id, _ := result(t, m.call("transfer-start", map[string]any{"src": Endpoint{Path: src}, "dst": Endpoint{Path: out}, "move": true, "rate_limit": 2 << 20}))["id"].(string)
	row := func() map[string]any {
		return result(t, m.call("transfer-list", map[string]any{"id": id}))["transfers"].([]any)[0].(map[string]any)
	}
	waitFor(t, "the move copies", func() bool { done, _ := row()["done"].(float64); return done > 0 })
	thingCaller{t, sp, "pane-one"}.mustHold("request-01", "checkout:"+a)
	waitFor(t, "the move ends", func() bool { state, _ := row()["state"].(string); return transferEnded(state) })
	why, _ := row()["error"].(string)
	if !strings.Contains(why, "pane pane-one on laptop") || !strings.HasSuffix(why, "The copy is done, but tuios stopped before it removed all of the source.") {
		t.Errorf("ASSERTION: the row does not say what is left: %q", why)
	}
	mustBe(t, true, src)
	mustBe(t, true, out)
}

func TestMkdirUnderHold(t *testing.T) {
	hub, far := startHubAndFar(t)
	waitForHostUp(t, hub, "build")
	sp, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	m := mover{t, sp}
	for _, host := range []string{"", "build"} {
		socket := sp
		if host != "" {
			socket = far.socket
		}
		repo := makeCheckout(t)
		thingCaller{t, socket, "pane-one"}.mustHold("request-01", "checkout:"+repo)
		dir := filepath.Join(repo, "new")
		src := putFile(t, filepath.Join(t.TempDir(), "file"))
		for _, pass := range []string{"", "request-01"} {
			id := result(t, m.call("transfer-start", map[string]any{
				"src": Endpoint{Path: src}, "dst": Endpoint{Host: host, Path: dir},
				"place": "into", "mkdir": true, "hold": pass,
			}))["id"]
			var row map[string]any
			waitFor(t, "the copy ends", func() bool {
				row = result(t, m.call("transfer-list", map[string]any{"id": id}))["transfers"].([]any)[0].(map[string]any)
				return transferEnded(row["state"].(string))
			})
			if pass == "" {
				if row["code"] != ErrVerbHeld {
					t.Errorf("copy to %q: %v", host, row)
				}
				mustBe(t, false, dir)
			} else {
				if row["state"] != transferDone {
					t.Errorf("copy under its hold to %q: %v", host, row)
				}
				mustBe(t, true, filepath.Join(dir, "file"))
			}
		}
	}
}
