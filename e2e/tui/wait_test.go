package tuie2e

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type failer interface {
	Helper()
	Fatalf(format string, args ...any)
}

const (
	pollFirst = 5 * time.Millisecond
	pollMax   = 100 * time.Millisecond
)

var (
	timeScaleOnce  sync.Once
	timeScaleValue = 1.0
)

func scaled(d time.Duration) time.Duration {
	timeScaleOnce.Do(func() {
		if v, err := strconv.ParseFloat(os.Getenv("TUIOS_E2E_TIME_SCALE"), 64); err == nil && v > 0 {
			timeScaleValue = v
		}
	})
	return time.Duration(float64(d) * timeScaleValue)
}

func waitUntil(t failer, what string, timeout time.Duration, probe func() (done bool, state string)) {
	t.Helper()
	timeout = scaled(timeout)
	start := time.Now()
	deadline := start.Add(timeout)
	pace := newPollPace(pollMax)
	end := castWait(t, what, timeout)
	var state string
	for {
		var done bool
		if done, state = probe(); done {
			end("satisfied", "")
			return
		}
		if !time.Now().Before(deadline) {
			end("timeout", "ASSERTION: "+what)
			t.Fatalf("ASSERTION: %s\nwaited %s, the last state was:\n%s", what, time.Since(start).Round(time.Millisecond), state)
		}
		pace.waitUntil(deadline)
	}
}

type pollPace struct{ gap, most time.Duration }

func newPollPace(most time.Duration) *pollPace {
	return &pollPace{gap: min(pollFirst, most), most: most}
}

func (p *pollPace) wait() { p.waitUntil(time.Time{}) }

func (p *pollPace) waitUntil(deadline time.Time) {
	d := p.gap
	if !deadline.IsZero() {
		d = min(d, time.Until(deadline))
	}
	time.Sleep(d)
	p.gap = min(p.gap*2, p.most)
}

func stayTrue(t failer, what string, d time.Duration, probe func() (ok bool, state string)) {
	t.Helper()
	d = scaled(d)
	deadline := time.Now().Add(d)
	for {
		if ok, state := probe(); !ok {
			t.Fatalf("ASSERTION: %s\nit stopped holding after %s, the state was:\n%s", what, d-time.Until(deadline), state)
		}
		if !time.Now().Before(deadline) {
			return
		}
		time.Sleep(min(pollMax, time.Until(deadline)))
	}
}

func pause(t *testing.T, why string, d time.Duration) {
	t.Helper()
	t.Logf("pause %s: %s", d, why)
	time.Sleep(scaled(d))
}

var settleSeq atomic.Int64

func settled(t *testing.T, term *tuitest.Terminal, why string, d time.Duration) {
	t.Helper()
	marks := settleMarksOf(term)
	if marks == "" {
		pause(t, why, d)
		return
	}
	start, probes := time.Now(), 0
	var a settleAnswer
	waitUntil(t, "the client settles: "+why, uiTimeout, func() (bool, string) {
		probes++
		a = settleProbe(t, term, marks)
		return !a.screen || !a.busy, "an animation runs"
	})
	if !a.screen {
		pause(t, why, d)
		return
	}
	t.Logf("settled in %s, %d probes, read %d of %d bytes: %s", time.Since(start).Round(time.Millisecond), probes, a.read, a.sent, why)
}

func settleScreen(term *tuitest.Terminal, timeout time.Duration) error {
	marks := settleMarksOf(term)
	if marks == "" {
		return term.WaitStable(timeout)
	}
	var a settleAnswer
	if msg := failureOf(func(f failer) {
		waitUntil(f, "the client settles", timeout, func() (bool, string) {
			a = settleProbe(f, term, marks)
			return !a.screen || !a.busy, "an animation runs"
		})
	}); msg != "" {
		return errors.New(msg)
	}
	if !a.screen {
		return term.WaitStable(timeout)
	}
	return nil
}

func sendSettled(t *testing.T, term *tuitest.Terminal, keys ...any) {
	t.Helper()
	sendSettledBeat(t, term, 150*time.Millisecond, keys...)
}

func sendSettledBeat(t *testing.T, term *tuitest.Terminal, beat time.Duration, keys ...any) {
	t.Helper()
	for _, k := range keys {
		if err := term.SendKeys(k); err != nil {
			t.Fatalf("send %q: %v", k, err)
		}
		if loneEsc(k) {
			pause(t, "a lone esc is read as esc only once the escape timeout ends", insertGuard)
		}
		settled(t, term, "the client draws the key", beat)
	}
}

// settleGap stands between two reads that must agree, in place of a fixed
// pause of d. It returns an eighth of d after every client started under base
// has taken all the input it was sent, pushed its state to the daemon and
// drawn its frame, so what one client's push starts in another client shows in
// the next read. With no client that answers a settle probe there is nothing
// to ask, and it waits d.
func settleGap(base string, d time.Duration) {
	if clientsSettle(base) {
		d /= 8
	}
	time.Sleep(scaled(d))
}

func clientsSettle(base string) bool {
	asked, all := 0, true
	clientBases.Range(func(k, v any) bool {
		term := k.(*tuitest.Terminal)
		if v.(string) != base {
			return true
		}
		if _, exited := term.ExitCode(); exited {
			return true
		}
		marks := settleMarksOf(term)
		if marks == "" || procStopped(term.Pid()) {
			all = false
			return false
		}
		asked++
		var a settleAnswer
		if failureOf(func(f failer) {
			waitUntil(f, "the client settles", uiTimeout, func() (bool, string) {
				a = settleProbe(f, term, marks)
				return !a.busy, "an animation runs"
			})
		}) != "" {
			all = false
		}
		return all
	})
	return all && asked > 0
}

func procStopped(pid int) bool {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	_, rest, _ := strings.Cut(string(b), ") ")
	return strings.HasPrefix(rest, "T")
}

func settleMarksOf(term *tuitest.Terminal) string {
	v, ok := clientStarts.Load(term)
	if !ok {
		return ""
	}
	marks := v.(clientStart).marks
	if marks == "" {
		return ""
	}
	if _, err := os.Stat(marks); err != nil {
		return ""
	}
	return marks
}

func settleProbe(t failer, term *tuitest.Terminal, marks string) settleAnswer {
	t.Helper()
	id := strconv.FormatInt(settleSeq.Add(1), 10)
	if err := term.Type("\x1b_tuios-settle;" + id + "\x1b\\"); err != nil {
		t.Fatalf("send settle probe %s: %v", id, err)
	}
	var a settleAnswer
	waitUntil(t, "the client answers settle probe "+id, uiTimeout, func() (bool, string) {
		var ok bool
		a, ok = readSettleAnswer(marks, id)
		return ok, "no answer for probe " + id + " in " + marks
	})
	if n, ok := simSent(term); ok {
		a.sent = n
	}
	if !a.screen {
		return a
	}
	waitUntil(t, "the terminal reads the frame before settle probe "+id, uiTimeout, func() (bool, string) {
		a.read, _ = term.Progress()
		return a.read >= a.sent, fmt.Sprintf("read %d of the %d bytes the client wrote", a.read, a.sent)
	})
	return a
}

type settleAnswer struct {
	sent, read   int64
	busy, screen bool
}

func readSettleAnswer(marks, id string) (settleAnswer, bool) {
	b, err := os.ReadFile(marks)
	if err != nil {
		return settleAnswer{}, false
	}
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) != 4 || f[0] != id {
			continue
		}
		sent, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			return settleAnswer{}, false
		}
		return settleAnswer{sent: sent, busy: f[2] == "true", screen: f[3] == "true"}, true
	}
	return settleAnswer{}, false
}

type fakeT struct{ msg string }

func (*fakeT) Helper() {}

func (f *fakeT) Fatalf(format string, args ...any) {
	f.msg = fmt.Sprintf(format, args...)
	panic(f)
}

func failureOf(fn func(failer)) (msg string) {
	f := &fakeT{}
	defer func() {
		if r := recover(); r != nil && r != any(f) {
			panic(r)
		}
		msg = f.msg
	}()
	fn(f)
	return ""
}

// TestWaitsFailWithTheirAssertionAndLastState holds the failure text: the
// assertion, how long it waited or held, and the last state the probe saw,
// because a timeout that says only "timed out" cannot be debugged from a CI
// log. It also holds the other side: a wait on a true condition and a held
// condition both pass.
func TestWaitsFailWithTheirAssertionAndLastState(t *testing.T) {
	msg := failureOf(func(f failer) {
		waitUntil(f, "the thing happens", 60*time.Millisecond, func() (bool, string) { return false, "still nothing" })
	})
	for _, want := range []string{"ASSERTION: the thing happens", "waited", "still nothing"} {
		if !strings.Contains(msg, want) {
			t.Errorf("waitUntil failed with %q, which lacks %q", msg, want)
		}
	}
	msg = failureOf(func(f failer) {
		stayTrue(f, "it holds", 200*time.Millisecond, func() (bool, string) { return false, "it broke" })
	})
	for _, want := range []string{"ASSERTION: it holds", "stopped holding", "it broke"} {
		if !strings.Contains(msg, want) {
			t.Errorf("stayTrue failed with %q, which lacks %q", msg, want)
		}
	}
	if msg := failureOf(func(f failer) {
		waitUntil(f, "already true", time.Second, func() (bool, string) { return true, "" })
		stayTrue(f, "still true", 60*time.Millisecond, func() (bool, string) { return true, "" })
	}); msg != "" {
		t.Errorf("a true condition failed: %s", msg)
	}
}

func waitTextOf(t failer, what string, timeout time.Duration, read func() string, ok func(string) bool) string {
	t.Helper()
	var got string
	waitUntil(t, what, timeout, func() (bool, string) {
		got = read()
		return ok(got), got
	})
	return got
}

func waitFileHas(t failer, path, what string, timeout time.Duration, ok func(string) bool) string {
	t.Helper()
	return waitTextOf(t, what+" ("+path+")", timeout, func() string {
		data, _ := os.ReadFile(path) //nolint:gosec // a file of the calling test's own
		return string(data)
	}, ok)
}

func waitFileExists(t failer, path, what string, timeout time.Duration) {
	t.Helper()
	waitUntil(t, what, timeout, func() (bool, string) {
		_, err := os.Stat(path)
		return err == nil, path + " is not there yet"
	})
}

func modelLinkDelay(d time.Duration) { time.Sleep(d) }
