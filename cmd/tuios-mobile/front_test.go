package main

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// slowDoor passes TCP connections to addr, with a wait on each piece both ways.
func slowDoor(t *testing.T, addr string, wait time.Duration) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	type piece struct {
		at   time.Time
		data []byte
	}
	pass := func(to, from net.Conn) {
		pieces := make(chan piece, 4096)
		go func() {
			defer close(pieces)
			for {
				b := make([]byte, 32<<10)
				n, err := from.Read(b)
				if n > 0 {
					pieces <- piece{time.Now().Add(wait), b[:n]}
				}
				if err != nil {
					return
				}
			}
		}()
		for p := range pieces {
			time.Sleep(time.Until(p.at))
			if _, err := to.Write(p.data); err != nil {
				break
			}
		}
		_ = to.Close()
		go func() { _, _ = io.Copy(io.Discard, from) }()
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				d, err := net.Dial("tcp", addr)
				if err != nil {
					_ = c.Close()
					return
				}
				go pass(d, c)
				pass(c, d)
			}()
		}
	}()
	return ln.Addr().String()
}

// TestPageShowsTheLinkAfterAReturn: the person leaves the app for a moment and
// comes back. The page draws as it comes to the front, and after that only when
// the backend says that something changed.
// It must show the machine as connected again, also when the link comes back
// before the next look at it.
func TestPageShowsTheLinkAfterAReturn(t *testing.T) {
	r := newTouchRig(t)
	r.serveTRP(testknob.Env + "=trp_no_quic=1")
	r.learn()
	file := filepath.Join(r.dir, "machines.json")
	var list []saved
	data, _ := os.ReadFile(file)
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	list[0].TRPAddr = slowDoor(t, list[0].TRPAddr, 40*time.Millisecond)
	data, _ = json.Marshal(list)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	dirty := make(chan struct{}, 1)
	b, err := newBackend(r.dir, func() { poke(dirty) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopAll(b) })
	r.up(b, "tuios://", 20*time.Second)
	for i := range 4 {
		b.SetAway(true)
		b.SetAway(false)
		var page phone.Machine
		sawDown := false
		for frames := time.Now(); !sawDown && time.Since(frames) < time.Second; time.Sleep(4 * time.Millisecond) {
			page = b.Snapshot().Machines[0]
			sawDown = !page.Up()
		}
		for end := time.After(5 * time.Second); end != nil; {
			select {
			case <-dirty:
				page = b.Snapshot().Machines[0]
				sawDown = sawDown || !page.Up()
			case <-end:
				end = nil
			}
		}
		t.Logf("return %d: the page showed the break %v, and then %q", i+1, sawDown, page.Status.Text)
		if !page.Up() {
			t.Errorf("return %d: the page still shows %q 5 s after the return, and the link is up: %v", i+1, page.Status.Text, b.Snapshot().Machines[0].Up())
		}
	}
}
