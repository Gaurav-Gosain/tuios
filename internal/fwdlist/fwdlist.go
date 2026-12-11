// Package fwdlist lists the forwards that tuios forward runs on this machine,
// so that a client can show them and stop them.
//
// Each running forward listens on a Unix socket in a folder of the user's
// runtime folder. A connection to that socket reads one JSON line that names
// the forward. A client that then writes "stop" ends the forward. A socket
// that refuses connections is left over from a forward that ended without
// cleanup, and List removes it. The socket, not a process id, names the
// forward, so a reused process id can never stop another program.
package fwdlist

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Record is one forward that tuios forward runs.
type Record struct {
	// Host is the far machine and Port the port on its loopback.
	Host string `json:"host"`
	Port int    `json:"port"`
	// Local is the port the forward listens on here.
	Local int `json:"local"`
	// V6 is set when the forward also listens on ::1.
	V6 bool `json:"v6,omitempty"`
	// Pane and Session name the pane that ran the forward, when it ran in a
	// tuios pane.
	Pane    string `json:"pane,omitempty"`
	Session string `json:"session,omitempty"`
	PID     int    `json:"pid"`
	// Sock is the control socket. It is not sent: List fills it in.
	Sock string `json:"-"`
}

const stopWord = "stop"

const dialTimeout = 500 * time.Millisecond

// Serve announces rec in dir until ctx ends. stop runs when a client asks the
// forward to stop. The returned function removes the socket. When the socket
// can not be made, Serve returns an error and the forward runs on unlisted.
func Serve(ctx context.Context, dir string, rec Record, stop func()) (func(), error) {
	if dir == "" {
		return func() {}, errors.New("no folder for the list of forwards")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return func() {}, err
	}
	path := filepath.Join(dir, strconv.Itoa(rec.PID)+"-"+strconv.Itoa(rec.Local)+".sock")
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return func() {}, err
	}
	_ = os.Chmod(path, 0o600)
	line, err := jsonx.Marshal(rec)
	if err != nil {
		_ = ln.Close()
		return func() {}, err
	}
	line = append(line, '\n')
	var once sync.Once
	done := func() {
		once.Do(func() {
			_ = ln.Close()
			_ = os.Remove(path)
		})
	}
	go func() {
		<-ctx.Done()
		done()
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go answer(c, line, func() {
				done()
				stop()
			})
		}
	}()
	return done, nil
}

func answer(c net.Conn, line []byte, stop func()) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(line); err != nil {
		return
	}
	word, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || strings.TrimSpace(word) != stopWord {
		return
	}
	stop()
	_, _ = c.Write([]byte("ok\n"))
}

// List reads the forwards that run now, by host, then port. It removes the
// sockets of forwards that ended.
func List(dir string) []Record {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var out []Record
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sock") {
			continue
		}
		s := filepath.Join(dir, entry.Name())
		wg.Go(func() {
			rec, err := read(s)
			if err != nil {
				if gone(err) {
					_ = os.Remove(s)
				}
				return
			}
			mu.Lock()
			out = append(out, rec)
			mu.Unlock()
		})
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		return a.Local < b.Local
	})
	return out
}

func gone(err error) bool {
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "dial" {
		return false
	}
	return errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "connection refused")
}

func read(sock string) (Record, error) {
	c, err := net.DialTimeout("unix", sock, dialTimeout)
	if err != nil {
		return Record{}, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(dialTimeout))
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return Record{}, err
	}
	var rec Record
	if err := jsonx.Unmarshal(line, &rec); err != nil {
		return Record{}, err
	}
	rec.Sock = sock
	return rec, nil
}

// Stop asks the forward on sock to stop and waits for its answer. The forward
// leaves the list before it answers, so a List after Stop does not show it.
func Stop(sock string) error {
	c, err := net.DialTimeout("unix", sock, dialTimeout)
	if err != nil {
		return errors.New("the forward stopped already")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	r := bufio.NewReader(c)
	if _, err := r.ReadBytes('\n'); err != nil {
		return err
	}
	if _, err := c.Write([]byte(stopWord + "\n")); err != nil {
		return err
	}
	ok, err := r.ReadString('\n')
	if err != nil || strings.TrimSpace(ok) != "ok" {
		return errors.New("the forward did not answer")
	}
	return nil
}
