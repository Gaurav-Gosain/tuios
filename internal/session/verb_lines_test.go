package session

import (
	"bufio"
	"bytes"
	"errors"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// TestVerbLinesHoldBoundedMemory is a security boundary: any process that
// can reach the socket can send request lines, so what a line may hold must
// stay bounded however large it claims to be and however many arrive.
//
// How the bound could fail, written down first:
//   - A line could grow without limit. One past maxVerbLine must be refused
//     before it is all in memory.
//   - Many large lines at once could each take their share. With the budget
//     taken, a large line must be refused, not read.
//   - A refused or finished line could keep its share, so the budget runs
//     dry for good. After done, the budget must be whole again.
//   - A small line could be held to the budget too, which would lock out
//     every request while the budget is taken. A small line must still pass.
//   - Large lines could starve each other: each holding part of the budget
//     while it waits for the rest. Six at once must all be read in turn.
func TestVerbLinesHoldBoundedMemory(t *testing.T) {
	d := &Daemon{}
	client, server := net.Pipe()
	defer func() { _ = client.Close() }()
	defer func() { _ = server.Close() }()
	lr := &verbLineReader{d: d, cs: &connState{conn: server}, br: bufio.NewReaderSize(server, 64*1024)}
	budget := d.readBudgetFor(&connState{})

	send := func(b []byte) {
		go func() { _, _ = client.Write(b) }()
	}

	send(append(bytes.Repeat([]byte("x"), maxVerbLine+1), '\n'))
	if _, err := lr.next(); !errors.Is(err, errVerbLineTooLong) {
		t.Fatalf("a line of %d bytes read as %v, want errVerbLineTooLong", maxVerbLine+1, err)
	}
	lr.done()
	if !budgetWhole(budget) {
		t.Fatal("after the refusal the budget is not whole")
	}

	_ = client.Close()
	client, server = net.Pipe()
	lr = &verbLineReader{d: d, cs: &connState{conn: server}, br: bufio.NewReaderSize(server, 64*1024)}

	full, ok := budget.acquire(personBudgetBytes, time.Second)
	if !ok {
		t.Fatal("could not take the budget")
	}
	send(append(bytes.Repeat([]byte("y"), 200<<10), '\n'))
	start := time.Now()
	if _, err := lr.next(); !errors.Is(err, errVerbLineBusy) {
		t.Fatalf("a large line with the budget taken read as %v, want errVerbLineBusy", err)
	}
	if waited := time.Since(start); waited > 2*lineBudgetWait {
		t.Fatalf("the refusal took %v, more than the wait of %v", waited, lineBudgetWait)
	}
	_ = client.Close()
	client, server = net.Pipe()
	lr = &verbLineReader{d: d, cs: &connState{conn: server}, br: bufio.NewReaderSize(server, 64*1024)}
	send([]byte(`{"id":1,"verb":"hello"}` + "\n"))
	if line, err := lr.next(); err != nil || !bytes.Contains(line, []byte("hello")) {
		t.Fatalf("a small line with the budget taken read as %q, %v", line, err)
	}
	full()

	send(append(bytes.Repeat([]byte("z"), 1<<20), '\n'))
	line, err := lr.next()
	if err != nil || len(line) != 1<<20 {
		t.Fatalf("a 1 MiB line read as %d bytes, %v", len(line), err)
	}
	if budgetWhole(budget) {
		t.Fatalf("a 1 MiB line held none of the budget")
	}
	lr.done()
	if !budgetWhole(budget) {
		t.Fatal("after done the budget is not whole")
	}

	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		c, s := net.Pipe()
		defer func() { _ = c.Close(); _ = s.Close() }()
		r := &verbLineReader{d: d, cs: &connState{conn: s}, br: bufio.NewReaderSize(s, connReadBuffer)}
		go func() { _, _ = c.Write(append(bytes.Repeat([]byte("w"), 1<<20), '\n')) }()
		wg.Go(func() {
			if _, err := r.next(); err != nil {
				errs <- err
				return
			}
			time.Sleep(100 * time.Millisecond)
			r.done()
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("a large line was not read: %v", err)
	}
	if !budgetWhole(budget) {
		t.Fatal("after six lines the budget is not whole")
	}
}

// TestALargeLineMayBeSlowButNotStuck: a file of 8 MB arrives over a link of
// 100 KB/s. A line that stops, or that comes one byte at a time, ends after
// about 30 seconds, so it cannot hold the budget.
func TestALargeLineMayBeSlowButNotStuck(t *testing.T) {
	for _, c := range []struct {
		name  string
		size  int
		chunk int
		every time.Duration
		limit time.Duration
	}{
		{"slow", 11200 << 10, 10 << 10, 100 * time.Millisecond, 0},
		{"stopped", 2*largeVerbLine + 1, 1, 0, largeLineDeadline + time.Second},
		{"one byte at a time", 1 << 20, 1, time.Second, largeLineDeadline + 5*time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, server := net.Pipe()
				r := &verbLineReader{d: &Daemon{}, cs: &connState{conn: server}, br: bufio.NewReaderSize(server, connReadBuffer)}
				var sender sync.WaitGroup
				sender.Go(func() {
					_, _ = client.Write(bytes.Repeat([]byte("x"), min(c.size, 2*largeVerbLine)))
					for sent := 2 * largeVerbLine; sent < c.size; sent += c.chunk {
						time.Sleep(c.every)
						if _, err := client.Write(bytes.Repeat([]byte("x"), c.chunk)); err != nil {
							return
						}
					}
					if c.limit == 0 {
						_, _ = client.Write([]byte("\n"))
					}
				})
				start := time.Now()
				line, err := r.next()
				r.done()
				took := time.Since(start)
				_ = client.Close()
				_ = server.Close()
				sender.Wait()
				if c.limit == 0 && (err != nil || len(line) < c.size) {
					t.Errorf("ASSERTION: read %d of %d bytes in %v: %v", len(line), c.size, took, err)
				}
				if c.limit > 0 && (err == nil || took > c.limit) {
					t.Errorf("ASSERTION: the line held the budget for %v: %v", took, err)
				}
			})
		})
	}
}

// TestASlowLineLeavesTheSharedBudget: a slow line holds the budget of the other
// machines for 30 seconds at most. Then it has the one place for slow lines, and
// a second slow line is told to try again. Every share comes back at the end.
func TestASlowLineLeavesTheSharedBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &Daemon{}
		peer := &connState{viaLink: true}
		budget := d.readBudgetFor(peer)
		read := func() chan error {
			client, server := net.Pipe()
			r := &verbLineReader{d: d, cs: &connState{conn: server, viaLink: true}, br: bufio.NewReaderSize(server, connReadBuffer)}
			ended := make(chan error, 1)
			go func() {
				_, _ = client.Write(bytes.Repeat([]byte("x"), 2*largeVerbLine))
				for range 1000 {
					time.Sleep(100 * time.Millisecond)
					if _, err := client.Write(bytes.Repeat([]byte("x"), 10<<10)); err != nil {
						return
					}
				}
				_, _ = client.Write([]byte("\n"))
			}()
			go func() {
				_, err := r.next()
				r.done()
				_ = server.Close()
				ended <- err
			}()
			return ended
		}
		first := read()
		time.Sleep(largeLineDeadline - time.Second)
		if budgetWhole(budget) {
			t.Fatal("the slow line does not hold the shared budget at first")
		}
		time.Sleep(2 * time.Second)
		if !budgetWhole(budget) {
			t.Fatal("ASSERTION: the slow line holds the shared budget after 30 seconds")
		}
		if err := <-read(); !errors.Is(err, errVerbLineBusy) {
			t.Errorf("ASSERTION: a second slow line ended with %v, want busy", err)
		}
		if err := <-first; err != nil {
			t.Errorf("ASSERTION: the first slow line ended with %v", err)
		}
		if !budgetWhole(budget) || !budgetWhole(d.slowLine) {
			t.Error("ASSERTION: a share did not come back")
		}
	})
}
