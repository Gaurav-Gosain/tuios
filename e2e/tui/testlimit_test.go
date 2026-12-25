package tuie2e

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const (
	testLimitLeast   = 2 * time.Minute
	testLimitMost    = 5 * time.Minute
	testLimitUnknown = 3 * time.Minute
	testLimitGrace   = 20 * time.Second
	testLimitExit    = 3
)

var measuredTimes = sync.OnceValue(func() map[string]time.Duration {
	f, err := os.Open("shardplan/durations.txt")
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	out := map[string]time.Duration{}
	for sc := bufio.NewScanner(f); sc.Scan(); {
		name, secs, ok := strings.Cut(sc.Text(), " ")
		if s, err := strconv.ParseFloat(strings.TrimSpace(secs), 64); ok && err == nil {
			out[name] = time.Duration(s * float64(time.Second))
		}
	}
	return out
})

func testLimit(name string) time.Duration {
	if d, err := time.ParseDuration(os.Getenv("TUIOS_E2E_TEST_LIMIT")); err == nil && d > 0 {
		return d
	}
	top, _, _ := strings.Cut(name, "/")
	d, ok := measuredTimes()[top]
	if !ok {
		return scaled(testLimitUnknown)
	}
	return scaled(min(max(3*d, testLimitLeast), testLimitMost))
}

func limitTest(t *testing.T, bases func() []string) {
	t.Helper()
	limit := testLimit(t.Name())
	var mu sync.Mutex
	ended := false
	timer := time.AfterFunc(limit, func() {
		mu.Lock()
		if ended {
			mu.Unlock()
			return
		}
		t.Errorf("ASSERTION: the test ran over its own limit of %s, so its programs are stopped now", limit)
		mu.Unlock()
		dumpHungTest(t.Name(), limit, bases())
		for _, pid := range testProcs(bases()) {
			if p, err := os.FindProcess(pid); err == nil && ownedBy(pid, bases()) {
				_ = p.Kill()
			}
		}
		<-time.After(testLimitGrace)
		mu.Lock()
		defer mu.Unlock()
		if !ended {
			fmt.Fprintf(os.Stderr, "e2e: %s still hangs %s after its programs stopped, so this run ends here\n--- FAIL: %s (hung)\n", t.Name(), testLimitGrace, t.Name())
			os.Exit(testLimitExit)
		}
	})
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		ended = true
		timer.Stop()
	})
}

func dumpHungTest(name string, limit time.Duration, bases []string) {
	var b strings.Builder
	fmt.Fprintf(&b, "e2e: %s ran over its limit of %s\n", name, limit)
	clientBases.Range(func(k, v any) bool {
		if underAny(v.(string), bases) {
			term := k.(*tuitest.Terminal)
			screen := make(chan string, 1)
			go func() { screen <- term.Snapshot() }()
			select {
			case s := <-screen:
				fmt.Fprintf(&b, "--- screen of the client with pid %d ---\n%s\n", term.Pid(), s)
			case <-time.After(2 * time.Second):
				b.WriteString("--- a client's screen is locked: a wait on it holds the lock, see the goroutines ---\n")
			}
		}
		return true
	})
	stacks := make([]byte, 8<<20)
	fmt.Fprintf(&b, "--- goroutines ---\n%s\n", stacks[:runtime.Stack(stacks, true)])
	fmt.Fprint(os.Stderr, b.String())
}
