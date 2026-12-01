package main

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

const hostAttachBudget = 30 * time.Second

type hostWait struct {
	host   string
	budget time.Duration
	out    io.Writer

	mu      sync.Mutex
	stage   string
	timer   *time.Timer
	done    bool
	expired bool
}

func startHostWait(host string, budget time.Duration, out io.Writer, closeConn func()) *hostWait {
	w := &hostWait{host: host, budget: budget, out: out}
	w.step(fmt.Sprintf("Connecting to %s. Waiting for the link...", host), "the link to "+host)
	w.timer = time.AfterFunc(budget, func() {
		w.mu.Lock()
		if w.done {
			w.mu.Unlock()
			return
		}
		w.expired = true
		w.mu.Unlock()
		closeConn()
	})
	return w
}

func (w *hostWait) step(line, stage string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return
	}
	w.stage = stage
	_, _ = fmt.Fprintln(w.out, line)
}

func (w *hostWait) stop() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.done = true
	if w.timer != nil {
		w.timer.Stop()
	}
	return !w.expired
}

func (w *hostWait) timedOut() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.expired
}

func (w *hostWait) err(cause error) error {
	w.mu.Lock()
	stage := w.stage
	w.mu.Unlock()
	return &diagnosticError{
		What:  fmt.Sprintf("The attach on %s did not finish in %d seconds. It waited for %s.", w.host, int(w.budget.Seconds()), stage),
		Cause: "the link or the tuios on " + w.host + " stopped answering.",
		Fix:   "run 'tuios hosts' to see the link, and 'tuios attach --host " + w.host + " NAME --ssh' to use ssh directly",
		Err:   cause,
	}
}

var hostWaitOut io.Writer = os.Stdout
