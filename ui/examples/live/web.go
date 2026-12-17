package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/ui/examples/gallery/app"
)

const (
	msgInput   = '0'
	msgOutput  = '1'
	msgResize  = '2'
	msgOptions = '6'
	msgClose   = '7'
	msgStats   = 's'
)

const (
	maxSessions = 30
	idleTimeout = 5 * time.Minute
	firstSize   = 10 * time.Second
	maxCols     = 300
	maxRows     = 100
	readBuf     = 64 << 10
)

var sessions atomic.Int32

type resize struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

type options struct {
	ReadOnly bool `json:"readOnly"`
	MaxCols  int  `json:"maxCols"`
	MaxRows  int  `json:"maxRows"`
	MaxCells int  `json:"maxCells"`
}

func serveSessions(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			println("accept:", err.Error())
			return
		}
		go session(c)
	}
}

type conn struct {
	net.Conn
	mu sync.Mutex
}

func (c *conn) send(typ byte, p []byte) error {
	b := make([]byte, 1+len(p))
	b[0] = typ
	copy(b[1:], p)
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.Conn.Write(b)
	return err
}

type output struct{ c *conn }

func (o output) Write(p []byte) (int, error) {
	if err := o.c.send(msgOutput, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

type reader struct {
	c    net.Conn
	buf  []byte
	cont bool
	typ  byte
}

func (r *reader) next() (byte, []byte, error) {
	n, err := r.c.Read(r.buf)
	if err != nil {
		return 0, nil, err
	}
	p := r.buf[:n]
	if !r.cont {
		if n == 0 {
			return 0, nil, nil
		}
		r.typ, p = p[0], p[1:]
	}
	r.cont = n == len(r.buf)
	return r.typ, p, nil
}

var peak atomic.Int32

func stats() []byte {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	b, _ := json.Marshal(map[string]any{
		"sessions": sessions.Load(), "peak": peak.Load(), "goroutines": runtime.NumGoroutine(),
		"heapMiB": ms.HeapInuse >> 20, "stackMiB": ms.StackSys >> 20, "sysMiB": ms.Sys >> 20, "gcs": ms.NumGC,
	})
	return b
}

func logMem(what string) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	println("session", what, "sessions", sessions.Load(), "heap MiB", ms.HeapInuse>>20, "sys MiB", ms.Sys>>20)
}

func clamp(cols, rows int) (int, int) {
	return min(max(cols, 20), maxCols), min(max(rows, 8), maxRows)
}

func session(nc net.Conn) {
	c := &conn{Conn: nc}
	defer nc.Close()
	rd := &reader{c: nc, buf: make([]byte, readBuf)}
	nc.SetReadDeadline(time.Now().Add(firstSize))
	typ, p, err := rd.next()
	nc.SetReadDeadline(time.Time{})
	if err != nil {
		return
	}
	if typ == msgStats {
		c.Conn.Write(stats())
		return
	}
	if sessions.Add(1) > maxSessions {
		sessions.Add(-1)
		c.send(msgOutput, []byte("\r\nThe gallery is full. Try again in a few minutes.\r\n"))
		c.send(msgClose, nil)
		return
	}
	defer sessions.Add(-1)
	if n := sessions.Load(); n > peak.Load() {
		peak.Store(n)
	}
	logMem("start")
	defer logMem("end")

	cols, rows := 80, 24
	if typ == msgResize && !rd.cont {
		var sz resize
		if json.Unmarshal(p, &sz) == nil && sz.Cols > 0 && sz.Rows > 0 {
			cols, rows = sz.Cols, sz.Rows
		}
	}
	cols, rows = clamp(cols, rows)
	opts, _ := json.Marshal(options{MaxCols: maxCols, MaxRows: maxRows, MaxCells: maxCols * maxRows})
	if c.send(msgOptions, opts) != nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in, inw := io.Pipe()
	prog := app.NewProgram(ctx, in, output{c}, cols, rows)

	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if time.Since(time.Unix(0, last.Load())) > idleTimeout {
					c.send(msgOutput, []byte("\x1b[?1049l\r\nThe session was idle for 5 minutes and closed. Reload the page to start again.\r\n"))
					cancel()
					return
				}
			}
		}
	}()
	go func() {
		defer cancel()
		defer inw.Close()
		var sz []byte
		for {
			typ, p, err := rd.next()
			if err != nil {
				return
			}
			switch typ {
			case msgInput:
				last.Store(time.Now().UnixNano())
				if _, err := inw.Write(p); err != nil {
					return
				}
			case msgResize:
				sz = append(sz, p...)
				if rd.cont {
					continue
				}
				var r resize
				if json.Unmarshal(sz, &r) == nil && r.Cols > 0 && r.Rows > 0 {
					w, h := clamp(r.Cols, r.Rows)
					prog.Send(bt.WindowSizeMsg{Width: w, Height: h})
				}
				sz = sz[:0]
			}
		}
	}()
	if _, err := prog.Run(); err != nil && !errors.Is(err, bt.ErrProgramKilled) && !errors.Is(err, context.Canceled) {
		println("session:", err.Error())
	}
	in.Close()
	c.send(msgClose, nil)
}
