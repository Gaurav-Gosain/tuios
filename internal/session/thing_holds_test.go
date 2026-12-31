package session

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type thingClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *thingClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *thingClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func useThingClock(d *Daemon, ask time.Duration) *thingClock {
	c := &thingClock{at: time.Now()}
	d.holds.mu.Lock()
	defer d.holds.mu.Unlock()
	d.holds.things.now, d.holds.things.ask = c.now, ask
	return c
}

func makeCheckout(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{".git/refs", ".git/objects", "src"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

type thingCaller struct {
	t    *testing.T
	sp   string
	pane string
}

func (c thingCaller) hold(id string, wait bool, things ...string) map[string]any {
	c.t.Helper()
	return callVerb(c.t, linkAs(c.t, c.sp, "laptop", c.pane), "hold-thing", map[string]any{
		"id": id, "things": things, "reason": "work of " + c.pane, "wait": wait,
	})
}

func (c thingCaller) renew(id string, number any) map[string]any {
	c.t.Helper()
	return callVerb(c.t, linkAs(c.t, c.sp, "laptop", c.pane), "hold-thing", map[string]any{"id": id, "number": number})
}

func (c thingCaller) release(id string, number any) map[string]any {
	c.t.Helper()
	params := map[string]any{"id": id, "release": true}
	if number != nil {
		params["number"] = number
	}
	return callVerb(c.t, linkAs(c.t, c.sp, "laptop", c.pane), "hold-thing", params)
}

func (c thingCaller) mustHold(id string, things ...string) float64 {
	c.t.Helper()
	return mustHave(c.t, c.hold(id, false, things...), c.pane+" does not hold the thing")
}

func mustHave(t *testing.T, resp map[string]any, why string) float64 {
	t.Helper()
	r := result(t, resp)
	n, _ := r["hold"].(map[string]any)["number"].(float64)
	if n == 0 {
		t.Fatalf("ASSERTION: %s: %v", why, r)
	}
	return n
}

func mustWaitThing(t *testing.T, resp map[string]any, behind, why string) {
	t.Helper()
	r := result(t, resp)
	if got, _ := r["hold"].(map[string]any)["waits_for"].(string); !strings.HasPrefix(got, "pane "+behind+" on laptop. Reason: ") {
		t.Fatalf("ASSERTION: %s: %v, want a wait behind %s", why, r, behind)
	}
}

// TestAHoldOnACheckoutCoversWhatIsInIt: a hold on a checkout, found from a
// path in it and through a link to it, stops a hold on a file in it and is
// stopped by one. Another checkout and a plain hold of the same words are
// free. A refusal is one sentence that names the holder, the age and the
// reason.
//
// Negative control: with thingsOverlap comparing the two names for equality,
// the file inside the held checkout is free.
func TestAHoldOnACheckoutCoversWhatIsInIt(t *testing.T) {
	d, sp := startTestDaemon(t)
	clock := useThingClock(d, time.Millisecond)
	repo, other := makeCheckout(t), makeCheckout(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}

	resp := one.hold("request-01", false, "checkout:"+filepath.Join(link, "src"))
	first := result(t, resp)["hold"].(map[string]any)["name"]
	n1 := mustHave(t, resp, "a free checkout was not given")
	if first != "checkout:"+repo {
		t.Fatalf("ASSERTION: the thing is %v, want the real top folder %s", first, repo)
	}
	clock.add(90 * time.Second)
	resp = two.hold("request-02", false, "file:"+filepath.Join(repo, "src", "new.go"))
	mustRefuse(t, resp, ErrVerbHeld, "a file in a held checkout was free")
	msg := resp["error"].(map[string]any)["message"].(string)
	for _, want := range []string{"checkout:" + repo + " is held by pane pane-one on laptop. It was taken 1m30s ago.", "Reason: work of pane-one."} {
		if !strings.Contains(msg, want) {
			t.Errorf("ASSERTION: the refusal %q does not say %q", msg, want)
		}
	}
	two.mustHold("request-03", "checkout:"+other)
	mustRefuse(t, one.hold("request-04", false, "checkout:"+repo), ErrVerbHeld, "a second request of the holder pane shared its hold")
	result(t, callVerb(t, dialVerb(t, sp), "take-hold", map[string]any{"name": "checkout:app", "reason": "plain", "ttl": 60000}))

	result(t, one.release("request-01", n1))
	n := two.mustHold("request-05", "file:"+filepath.Join(repo, "src", "new.go"))
	mustRefuse(t, one.hold("request-06", false, "checkout:"+repo), ErrVerbHeld, "a checkout with a held file in it was free")
	if n <= n1 {
		t.Errorf("ASSERTION: the number went from %v to %v", n1, n)
	}
	mustRefuse(t, one.hold("request-07", false, "checkout:"+t.TempDir()), ErrVerbInvalidParams, "a folder in no checkout was held as one")
	mustRefuse(t, one.hold("request-08", false, "checkout:src"), ErrVerbInvalidParams, "a relative path was taken")
}

// TestTheLineOfAHoldIsInOrder: two callers that wait get a held thing in the
// order they came, with rising numbers, and list-holds and the event name the
// holder and both waiters until then. A caller that asks for two things gets
// none while one of them is held.
//
// Negative control: with before going through the whole list, the third caller
// and the second wait for each other.
func TestTheLineOfAHoldIsInOrder(t *testing.T) {
	d, sp := startTestDaemon(t)
	useThingClock(d, time.Millisecond)
	repo, other := makeCheckout(t), makeCheckout(t)
	one, two, three := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}, thingCaller{t, sp, "pane-six"}
	n1 := one.mustHold("request-01", "checkout:"+repo)
	mustWaitThing(t, two.hold("request-02", true, "checkout:"+other, "checkout:"+repo), "pane-one", "the second caller")
	sub := d.events.subscribe(eventFilter{types: map[string]bool{EventHoldChanged: true}}, defaultEventQueue)
	defer d.events.unsubscribe(sub)
	mustWaitThing(t, three.hold("request-03", true, "file:"+filepath.Join(repo, "a")), "pane-one", "the third caller")

	rows := result(t, callVerb(t, dialVerb(t, sp), "list-holds", nil))["holds"].([]any)
	var said []string
	for _, r := range rows {
		row := r.(map[string]any)
		waits, _ := row["waits_for"].(string)
		said = append(said, row["name"].(string)+" "+row["label"].(string)+" < "+waits)
	}
	want := []string{
		"checkout:" + repo + " pane pane-one on laptop < ",
		"checkout:" + other + ", checkout:" + repo + " pane pane-two on laptop < pane pane-one on laptop. Reason: work of pane-one",
		"file:" + filepath.Join(repo, "a") + " pane pane-six on laptop < pane pane-one on laptop. Reason: work of pane-one",
	}
	if !slices.Equal(said, want) {
		t.Fatalf("ASSERTION: list-holds does not say who holds and who waits:\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
	if ev := <-sub.ch; ev.Action != "waiting" || ev.Hold.HolderRemotePane != "pane-six" {
		t.Errorf("ASSERTION: the event of the third caller is %+v", ev)
	}

	result(t, one.release("request-01", n1))
	n2 := mustHave(t, two.hold("request-02", true, "checkout:"+other, "checkout:"+repo), "the first in line did not get the hold")
	if n2 <= n1 {
		t.Errorf("ASSERTION: the number went from %v to %v", n1, n2)
	}
	mustWaitThing(t, three.hold("request-03", true, "file:"+filepath.Join(repo, "a")), "pane-two", "the third caller, after one release")
	result(t, two.release("request-02", n2))
	mustHave(t, three.hold("request-03", true, "file:"+filepath.Join(repo, "a")), "the last in line did not get the hold")
}

// TestALostAnswerNeverAddsAHold: the same request again gives the same number
// while it holds and the same place while it waits. Another pane cannot use
// its id. After a release the same request is a new one with a higher number,
// and the old number is worth nothing.
//
// Negative control: with find answering nothing, the repeat waits behind its
// own first request.
func TestALostAnswerNeverAddsAHold(t *testing.T) {
	d, sp := startTestDaemon(t)
	useThingClock(d, time.Millisecond)
	repo := "checkout:" + makeCheckout(t)
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}
	n := one.mustHold("request-01", repo)
	if again := one.mustHold("request-01", repo); again != n {
		t.Fatalf("ASSERTION: the repeat got number %v, want %v", again, n)
	}
	for range 3 {
		mustWaitThing(t, two.hold("request-02", true, repo), "pane-one", "a repeat of a waiting request")
	}
	if rows := d.thingRows(); len(rows) != 2 {
		t.Errorf("ASSERTION: the repeats left %d rows, want 2: %+v", len(rows), rows)
	}
	mustRefuse(t, two.hold("request-01", false, repo), ErrVerbStaleHold, "a pane got the hold of another pane by its id")
	mustRefuse(t, two.renew("request-01", n), ErrVerbStaleHold, "a pane renewed the hold of another pane")
	mustRefuse(t, two.release("request-01", n), ErrVerbStaleHold, "a pane released the hold of another pane")
	mustRefuse(t, one.release("request-01", n+1), ErrVerbStaleHold, "a wrong number released a hold")
	result(t, two.release("request-02", nil))
	result(t, one.release("request-01", n))
	mustRefuse(t, one.release("request-01", n), ErrVerbStaleHold, "a hold was released twice")
	if again := one.mustHold("request-01", repo); again <= n {
		t.Errorf("ASSERTION: a new hold has number %v, want more than %v", again, n)
	}
	mustRefuse(t, one.renew("request-01", n), ErrVerbStaleHold, "the number of an ended hold was renewed")
}

// TestASilentHolderLosesItsHold moves the wall clock of the home, as the sleep
// of the laptop or a lost link does for the holder. A renewal inside the ttl
// keeps the hold. After the ttl the next in line gets it, though no timer
// fired, and the late holder can renew, release and copy nothing.
//
// Negative control: with changeThings not ending what is past its ttl, the late renewal
// is served.
func TestASilentHolderLosesItsHold(t *testing.T) {
	d, sp := startTestDaemon(t)
	clock := useThingClock(d, time.Millisecond)
	dir := makeCheckout(t)
	repo, target := "checkout:"+dir, filepath.Join(dir, "a.txt")
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}
	n1 := one.mustHold("request-01", repo)

	clock.add(119 * time.Second)
	result(t, one.renew("request-01", n1))
	clock.add(119 * time.Second)
	mustWaitThing(t, two.hold("request-02", true, repo), "pane-one", "a caller inside the ttl of the holder")
	part := localCopyPart(t, d, target)
	commit := func(content, pass string) map[string]any {
		if err := os.WriteFile(part, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return callVerb(t, dialVerb(t, sp), "file-commit", map[string]any{"path": target, "conflict": "replace", "hold": pass})
	}
	result(t, commit("in time", "request-01"))
	mustRefuse(t, commit("no pass", ""), ErrVerbHeld, "a copy without the pass changed a held checkout")
	mustRefuse(t, commit("in line", "request-02"), ErrVerbStaleHold, "a copy of a caller that waits changed a held checkout")

	clock.add(2 * time.Second)
	mustRefuse(t, one.renew("request-01", n1), ErrVerbStaleHold, "a renewal after the ttl was served")
	mustRefuse(t, commit("late", "request-01"), ErrVerbStaleHold, "a copy after the ttl was put in place")
	mustRefuse(t, one.release("request-01", n1), ErrVerbStaleHold, "a release after the ttl was served")
	if n2 := mustHave(t, two.hold("request-02", true, repo), "the next in line did not get the hold"); n2 <= n1 {
		t.Errorf("ASSERTION: the number went from %v to %v", n1, n2)
	}
	if got, _ := os.ReadFile(target); string(got) != "in time" {
		t.Errorf("ASSERTION: the file holds %q, want the bytes of the copy that was in time", got)
	}
	if _, err := os.Stat(part); err == nil {
		t.Error("ASSERTION: a refused copy left its part file")
	}
	clock.add(3 * time.Minute)
	if rows := d.thingRows(); len(rows) != 0 {
		t.Errorf("ASSERTION: a hold past its ttl is listed: %v", rows)
	}
	result(t, commit("free", ""))
}

// TestTwoCallersThatWantEachOthersThingEnd: each of two callers holds one
// checkout and waits for the other's. When one gives up and lets go, the other
// gets both. When neither calls again, nothing is left after one ttl.
//
// Negative control: with the ttl only on entries that have a number, the
// waits stay in the list.
func TestTwoCallersThatWantEachOthersThingEnd(t *testing.T) {
	d, sp := startTestDaemon(t)
	clock := useThingClock(d, time.Millisecond)
	a, b := "checkout:"+makeCheckout(t), "checkout:"+makeCheckout(t)
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}
	n1, n2 := one.mustHold("request-01", a), two.mustHold("request-02", b)
	mustWaitThing(t, one.hold("request-03", true, b), "pane-two", "the first caller")
	mustWaitThing(t, two.hold("request-04", true, a), "pane-one", "the second caller")
	result(t, one.release("request-03", nil))
	result(t, one.release("request-01", n1))
	mustHave(t, two.hold("request-04", true, a), "the caller that stayed did not get the other thing")
	result(t, two.renew("request-02", n2))

	mustWaitThing(t, one.hold("request-05", true, a), "pane-two", "the first caller again")
	clock.add(ThingTTL)
	if rows := d.thingRows(); len(rows) != 0 {
		t.Errorf("ASSERTION: callers that are gone still hold or wait: %+v", rows)
	}
}

// TestHoldsOnThingsSurviveARestartOfTheirHome stops the daemon with one holder
// and two callers in line and starts another on its files. The holder renews
// with its number, and the line keeps its order.
//
// Negative control: with restoreThing empty, the renewal is refused.
func TestHoldsOnThingsSurviveARestartOfTheirHome(t *testing.T) {
	dir := t.TempDir()
	repo := "checkout:" + makeCheckout(t)
	d, sp := startTestDaemonInDir(t, dir)
	useThingClock(d, time.Millisecond)
	one, two, three := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}, thingCaller{t, sp, "pane-six"}
	n1 := one.mustHold("request-01", repo)
	mustWaitThing(t, two.hold("request-02", true, repo), "pane-one", "the second caller")
	mustWaitThing(t, three.hold("request-03", true, repo), "pane-one", "the third caller")
	d.Stop()

	d, sp = startTestDaemonInDir(t, dir)
	useThingClock(d, time.Millisecond)
	one.sp, two.sp, three.sp = sp, sp, sp
	result(t, one.renew("request-01", n1))
	mustWaitThing(t, three.hold("request-03", true, repo), "pane-one", "the third caller after a restart")
	result(t, one.release("request-01", n1))
	mustWaitThing(t, three.hold("request-03", true, repo), "pane-two", "the third caller behind the second")
	if n := mustHave(t, two.hold("request-02", true, repo), "the second caller did not get the hold"); n <= n1 {
		t.Errorf("ASSERTION: after a restart the number is %v, and %v was given before", n, n1)
	}
}

// TestADamagedLogGivesNoHoldUntilEveryLeaseEnded damages the file with the
// saved holds. The next daemon cannot know who held what, so it holds all
// things itself for the longest ttl. Then a caller that waits gets its hold.
//
// Negative control: with the hold of the daemon cut from loadMessages, the
// first request is granted.
func TestADamagedLogGivesNoHoldUntilEveryLeaseEnded(t *testing.T) {
	dir := t.TempDir()
	repo := "checkout:" + makeCheckout(t)
	d, sp := startTestDaemonInDir(t, dir)
	one, two := thingCaller{t, sp, "pane-one"}, thingCaller{t, sp, "pane-two"}
	n1 := one.mustHold("request-01", repo)
	d.Stop()
	data, err := os.ReadFile(messageLogPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("request-01")) {
		t.Fatalf("the log does not have the hold:\n%s", data)
	}
	data = bytes.ReplaceAll(data, []byte("request-01"), []byte("request-00"))
	if err := os.WriteFile(messageLogPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}

	d, sp = startTestDaemonInDir(t, dir)
	clock := useThingClock(d, time.Millisecond)
	one.sp, two.sp = sp, sp
	resp := two.hold("request-02", false, repo)
	mustRefuse(t, resp, ErrVerbHeld, "a hold was given while a lost one can still be used")
	if msg := resp["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "It was taken 0s ago") && !strings.Contains(msg, "It was taken 1s ago") {
		t.Errorf("ASSERTION: the refusal does not say since when: %s", msg)
	}
	mustRefuse(t, two.hold("request-02", false, "phone:abc"), ErrVerbHeld, "a phone was given while a lost hold can still be used")
	mustRefuse(t, one.renew("request-01", n1), ErrVerbStaleHold, "a lost hold was renewed")
	result(t, two.hold("request-03", true, repo))
	for range 3 {
		clock.add(80 * time.Second)
		if r := result(t, two.hold("request-03", true, repo)); r["hold"].(map[string]any)["number"] != nil {
			t.Fatalf("ASSERTION: a hold was given before the longest ttl ended: %v", r)
		}
	}
	clock.add(80 * time.Second)
	if n := mustHave(t, two.hold("request-03", true, repo), "the wait did not end"); n <= n1 {
		t.Errorf("ASSERTION: the number went from %v to %v", n1, n)
	}
}

// TestAThingIsFreeWhenItsPaneCloses: a pane on this machine holds a checkout
// and waits for another one. When it closes, both end, and the next caller in
// line has the checkout.
//
// Negative control: with endPaneThings not called from
// noteHoldPaneClosed, the caller waits on.
func TestAThingIsFreeWhenItsPaneCloses(t *testing.T) {
	d, sp := startTestDaemon(t)
	useThingClock(d, time.Millisecond)
	_, _, b := twoWindowSession(t, d, "work")
	repo, other := "checkout:"+makeCheckout(t), "checkout:"+makeCheckout(t)
	two := thingCaller{t, sp, "pane-two"}
	two.mustHold("request-00", other)

	d.setApprovalPeer(func(*connState) (bool, string) { return true, b })
	local := dialVerb(t, sp)
	mustHave(t, callVerb(t, local, "hold-thing", map[string]any{"id": "request-01", "things": []string{repo}, "reason": "rebase"}), "the pane did not get the hold")
	mustWaitThing(t, callVerb(t, local, "hold-thing", map[string]any{"id": "request-02", "things": []string{other}, "reason": "rebase", "wait": true}), "pane-two", "the pane")
	d.setApprovalPeer(nil)
	result(t, two.hold("request-03", true, repo))
	rows := d.thingRows()
	if len(rows) != 4 || !strings.Contains(rows[1].Label, "in session work") || !strings.Contains(rows[3].WaitsFor, "in session work") {
		t.Fatalf("ASSERTION: the rows do not name the pane: %+v", rows)
	}

	result(t, callVerb(t, dialVerb(t, sp), "close-window", map[string]any{"session": "work", "window": b}))
	waitFor(t, "the hold and the wait of the closed pane end", func() bool { return len(d.thingRows()) == 2 })
	mustHave(t, two.hold("request-03", true, repo), "the next in line did not get the hold of the closed pane")
}

// TestNoThingHeldCostsNothing: with no hold on a thing no timer is armed and a
// copy does not look up its path. The path is one that lookup would allocate
// for, so the test counts allocations.
//
// Negative control: with the idle return cut from heldAgainst, it allocates.
func TestNoThingHeldCostsNothing(t *testing.T) {
	d, sp := startTestDaemon(t)
	useThingClock(d, time.Millisecond)
	path := filepath.Join(makeCheckout(t), "src", "a")
	check := func(when string) {
		t.Helper()
		d.holds.mu.Lock()
		armed := d.holds.things.timer != nil
		d.holds.mu.Unlock()
		if armed {
			t.Errorf("ASSERTION: %s a timer is armed", when)
		}
		if n := testing.AllocsPerRun(100, func() { _ = d.heldAgainst(path, "") }); n != 0 {
			t.Errorf("ASSERTION: %s the check of a copy allocates %v times", when, n)
		}
	}
	check("before any hold")
	one := thingCaller{t, sp, "pane-one"}
	n := one.mustHold("request-01", "file:"+path)
	result(t, one.release("request-01", n))
	check("after the last hold")
}

func localCopyPart(t *testing.T, d *Daemon, target string) string {
	t.Helper()
	fsys, err := d.copyFS(access{}, nil, target, "")
	if err != nil {
		t.Fatal(err)
	}
	defer fsys.Close()
	return fsys.partName(target, "")
}
