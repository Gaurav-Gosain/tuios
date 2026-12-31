package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestACallerThatGaveUpDoesNotComeBackIntoTheLine: a caller repeats its
// request, which waits at the daemon, and leaves the line on another
// connection, as Ctrl+C in hold run does. The request that still waits must not
// put the caller back, or the next free hold goes to nobody for one ttl.
//
// Negative control: with the waited case cut from verbHoldThing, two rows are
// left.
func TestACallerThatGaveUpDoesNotComeBackIntoTheLine(t *testing.T) {
	d, sp := startTestDaemon(t)
	clock := useThingClock(d, 20*time.Second)
	repo := "checkout:" + makeCheckout(t)
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}
	one.mustHold("request-01", repo)
	mustWaitThing(t, two.hold("request-02", true, repo), "pane-one", "the second caller")
	before := d.thingRows()[1].ExpiresAt

	clock.add(time.Second)
	conn := linkAs(t, sp, "laptop", "pane-two")
	conn.send(t, fmt.Sprintf(`{"id":1,"verb":"hold-thing","params":{"id":"request-02","things":[%q],"reason":"again","wait":true}}`, repo))
	waitFor(t, "the repeated request waits", func() bool { return d.thingRows()[1].ExpiresAt > before })
	result(t, two.release("request-02", nil))
	result(t, conn.readResp(t))
	if rows := d.thingRows(); len(rows) != 1 {
		t.Fatalf("ASSERTION: a caller that left the line is in it again: %+v", rows)
	}
}

// TestALinkedMachineHoldsOnlyWhatItMayChange: a machine that may send mail and
// write files into one folder holds things in that folder only. It cannot hold
// the whole disk, which would refuse every copy of the person, and it does not
// learn which other folders are checkouts. A machine that may run commands
// here holds any checkout.
//
// Negative control: with mayHold answering nil, the hold on / is given.
func TestALinkedMachineHoldsOnlyWhatItMayChange(t *testing.T) {
	d, sp := startTestDaemon(t)
	useThingClock(d, time.Millisecond)
	t.Setenv("HOME", t.TempDir())
	repo, other := makeCheckout(t), makeCheckout(t)
	allow := func(what ...string) {
		d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: what, FilesRoots: []string{repo}}})
	}
	allow(config.LinkAllowMail, config.LinkAllowFiles)
	one := thingCaller{t, sp, "pane-one"}
	for i, thing := range []string{"file:/", "file:" + other + "/a", "checkout:" + other, "checkout:" + filepath.Dir(other), "file:" + filepath.Dir(repo)} {
		mustRefuse(t, one.hold(fmt.Sprintf("refused-%d", i), false, thing), ErrVerbForbidden, "a linked machine held "+thing)
	}
	one.mustHold("request-01", "checkout:"+repo)
	one.mustHold("request-02", "phone:R5CT20ABCDE")
	allow(config.LinkAllowMail, config.LinkAllowOpen)
	one.mustHold("request-03", "checkout:"+other)
}

// TestARenamedCheckoutIsStillHeld: the folder of a held checkout gets a new
// name. A second caller that names it, and a copy into it, are refused. A copy
// that would replace a link inside a held checkout is refused too, though the
// link leads out of it.
//
// Negative control: with dirIn answering false, the new name is free. With
// heldAgainst looking only at realPath, the link is replaced.
func TestARenamedCheckoutIsStillHeld(t *testing.T) {
	d, sp := startTestDaemon(t)
	useThingClock(d, time.Millisecond)
	repo := makeCheckout(t)
	outside := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(outside, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "link")); err != nil {
		t.Fatal(err)
	}
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}
	one.mustHold("request-01", "checkout:"+repo)
	if verr := d.heldAgainst(filepath.Join(repo, "link"), ""); verr == nil {
		t.Error("ASSERTION: a copy may replace a link in a held checkout")
	}
	moved := repo + "-new"
	if err := os.Rename(repo, moved); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(moved) })
	if verr := d.heldAgainst(filepath.Join(moved, "src", "a"), ""); verr == nil {
		t.Error("ASSERTION: a copy into a renamed held checkout is let through")
	}
	if verr := d.heldAgainst(filepath.Join(filepath.Dir(moved), "beside"), ""); verr != nil {
		t.Errorf("ASSERTION: a copy beside a held checkout is refused: %v", verr.Message)
	}
	mustRefuse(t, two.hold("request-02", false, "checkout:"+moved), ErrVerbHeld, "a renamed checkout was free")
}

// TestHoldsOnThingsHaveShortPlainNames: a thing with a long name or a control
// character is refused, and a reason loses its control characters.
//
// Negative control: with the first two cases cut from resolveThing, both names
// are kept.
func TestHoldsOnThingsHaveShortPlainNames(t *testing.T) {
	d, sp := startTestDaemon(t)
	useThingClock(d, time.Millisecond)
	one := thingCaller{t, sp, "pane-one"}
	resp := callVerb(t, linkAs(t, sp, "laptop", "pane-one"), "hold-thing", map[string]any{"id": "request-03", "things": []string{"phone:a"}, "reason": "a\x1b]0;b\x07\xe2\x80\xae c"})
	if got := result(t, resp)["hold"].(map[string]any)["reason"]; got != "a]0;b c" {
		t.Errorf("ASSERTION: the reason is %q", got)
	}
	mustRefuse(t, one.hold("request-01", false, "phone:\x1b[31mred"), ErrVerbInvalidParams, "an escape sequence was kept as a name")
	mustRefuse(t, one.hold("request-02", false, "phone:"+strings.Repeat("a", 5000)), ErrVerbInvalidParams, "a name of 5000 bytes was kept")
}

// TestOneMachineDoesNotTakeEveryPlace: one linked machine asks for as many
// holds as the daemon keeps, from many panes. Another machine still gets one.
//
// Negative control: with countOf answering 0, the other machine gets no place.
func TestOneMachineDoesNotTakeEveryPlace(t *testing.T) {
	d, sp := startTestDaemon(t)
	useThingClock(d, time.Millisecond)
	conns := []*verbConn{linkAs(t, sp, "laptop", "pane-one"), linkAs(t, sp, "laptop", "pane-two")}
	for i := range holdMaxCount {
		callVerb(t, conns[i%2], "hold-thing", map[string]any{"id": fmt.Sprintf("request-%d", i), "things": []string{fmt.Sprintf("phone:p%d", i)}, "reason": "many"})
	}
	resp := callVerb(t, linkAs(t, sp, "desktop", "pane-one"), "hold-thing", map[string]any{"id": "request-other", "things": []string{"phone:z"}, "reason": "one"})
	mustHave(t, resp, "another machine got no place")
}

// TestADamagedLogRefusesNoCopyOfAPersonWithoutHolds: the log is damaged, and it
// never had a hold on a thing. A copy goes in at once.
//
// Negative control: with hadThings answering true, the copy is refused.
func TestADamagedLogRefusesNoCopyOfAPersonWithoutHolds(t *testing.T) {
	dir := t.TempDir()
	d, sp := startTestDaemonInDir(t, dir)
	result(t, callVerb(t, dialVerb(t, sp), "take-hold", map[string]any{"name": "quiet", "reason": "timing", "ttl": 60000}))
	d.Stop()
	data, err := os.ReadFile(messageLogPath())
	if err != nil {
		t.Fatal(err)
	}
	at := strings.Index(string(data), "timing")
	if at < 0 {
		t.Fatalf("the log does not have the hold:\n%s", data)
	}
	data[at] ^= 1
	if err := os.WriteFile(messageLogPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	d, _ = startTestDaemonInDir(t, dir)
	if verr := d.heldAgainst(filepath.Join(t.TempDir(), "a"), ""); verr != nil {
		t.Fatalf("ASSERTION: a person who never held a thing cannot copy: %s", verr.Message)
	}
}

func TestKeepBothRespectsFinalName(t *testing.T) {
	d, sp := startTestDaemon(t)
	dir := t.TempDir()
	target := putFile(t, filepath.Join(dir, "a.txt"))
	next := filepath.Join(dir, "a 2.txt")
	thingCaller{t, sp, "pane-one"}.mustHold("request-01", "file:"+next)
	putFile(t, localCopyPart(t, d, target))
	m := mover{t, sp}
	resp := m.call("file-commit", map[string]any{"path": target, "conflict": "keep-both"})
	mustBe(t, false, next)
	mustRefuse(t, resp, ErrVerbHeld, "the copy used the reserved name")
}

func TestRenameAfterHoldRestore(t *testing.T) {
	state := t.TempDir()
	d, sp := startTestDaemonInDir(t, state)
	repo := makeCheckout(t)
	thingCaller{t, sp, "pane-one"}.mustHold("request-01", "checkout:"+repo)
	d.Stop()
	d, _ = startTestDaemonInDir(t, state)
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(repo, moved); err != nil {
		t.Fatal(err)
	}
	if verr := d.heldAgainst(filepath.Join(moved, "src", "a"), ""); verr == nil || verr.Code != ErrVerbHeld {
		t.Fatalf("renamed checkout after restart: %v", verr)
	}
}

func TestHeldRangeWrites(t *testing.T) {
	hub, far := startHubAndFar(t)
	waitForHostUp(t, hub, "build")
	sp, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	local, remote := makeCheckout(t), makeCheckout(t)
	thingCaller{t, sp, "pane-one"}.mustHold("local-01", "checkout:"+local)
	thingCaller{t, far.socket, "pane-two"}.mustHold("remote-01", "checkout:"+remote)
	target := filepath.Join(local, "out")
	dst := fileEnd{d: hub}
	w, _, err := dst.openWriteRange(t.Context(), target, "ab", 0, 1, 0, false, nil)
	if err == nil {
		_ = w.Close()
		t.Error("opened a local range without the hold")
	}
	mustBe(t, false, partPath(target, "ab"))
	dst.host, dst.hold = "build", "remote-01"
	w, finish, err := dst.openWriteRange(t.Context(), filepath.Join(remote, "out"), "ab", 0, 1, 0, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("x")); err != nil {
		_ = w.Close()
		t.Fatal(err)
	}
	if err := finish(); err != nil {
		t.Fatal(err)
	}
}
