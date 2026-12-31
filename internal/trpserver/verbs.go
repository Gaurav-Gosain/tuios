package trpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonsock"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// MaxResult is the largest verb result that fits in one VerbResult frame.
const MaxResult = frame.MaxSize - 64

const maxLine = 16 << 20

const maxIdleVerbConns = 8

type daemonConn struct {
	conn    net.Conn
	br      *bufio.Reader
	once    sync.Once
	release func()
}

func (d *daemonConn) close() {
	_ = d.conn.Close()
	d.once.Do(func() {
		if d.release != nil {
			d.release()
		}
	})
}

func (q *quota) dial(socketPath string) (*daemonConn, error) {
	if !q.takeConn() {
		return nil, errTooManyConns
	}
	d, err := dialDaemon(socketPath)
	if err != nil {
		q.giveConn()
		return nil, err
	}
	d.release = q.giveConn
	return d, nil
}

func dialDaemon(socketPath string) (*daemonConn, error) {
	conn, err := daemonsock.Dial(socketPath)
	if err != nil {
		return nil, errfmt.Errorf(trplink.ReasonDaemonDown+": %w", err)
	}
	return &daemonConn{conn: conn, br: bufio.NewReaderSize(conn, 64<<10)}, nil
}

func isPlainJSONName(s string) bool {
	for i := range len(s) {
		c := s[i]
		if c < 0x20 || c > 0x7e || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

func (d *daemonConn) request(name string, params []byte) error {
	params = bytes.TrimSpace(params)
	if len(params) == 0 {
		params = []byte("{}")
	} else if !json.Valid(params) {
		return errors.New("params is not valid JSON")
	} else if bytes.ContainsAny(params, "\r\n") {
		var compact bytes.Buffer
		compact.Grow(len(params))
		if err := json.Compact(&compact, params); err != nil {
			return errors.New("params is not valid JSON")
		}
		params = compact.Bytes()
	}
	line := make([]byte, 0, 32+len(name)+len(params))
	line = append(line, `{"id":1,"verb":`...)
	if isPlainJSONName(name) {
		line = append(line, '"')
		line = append(line, name...)
		line = append(line, '"')
	} else {
		enc, err := jsonx.Marshal(name)
		if err != nil {
			return err
		}
		line = append(line, enc...)
	}
	line = append(line, `,"params":`...)
	line = append(line, params...)
	line = append(line, "}\n"...)
	_, err := d.conn.Write(line)
	return err
}

func (d *daemonConn) readLine() ([]byte, error) {
	var line []byte
	for {
		part, err := d.br.ReadSlice('\n')
		line = append(line, part...)
		if err == nil {
			return bytes.TrimRight(line, "\r\n"), nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
		if len(line) > maxLine {
			return nil, errors.New("the daemon sent a line over 16 MiB")
		}
	}
}

type verbReply struct {
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

func verbResult(id uint64, line []byte) *msg.VerbResult {
	var r verbReply
	if err := jsonx.Unmarshal(line, &r); err != nil {
		return &msg.VerbResult{ID: id, Error: "the daemon sent a reply that is not JSON"}
	}
	if len(r.Error) > 0 && string(r.Error) != "null" {
		var e struct {
			Message string `json:"message"`
		}
		_ = jsonx.Unmarshal(r.Error, &e)
		if e.Message == "" {
			e.Message = "the verb failed"
		}
		return &msg.VerbResult{ID: id, Result: r.Error, Error: clip(e.Message, 1024)}
	}
	if len(r.Result) > MaxResult {
		return &msg.VerbResult{ID: id, Error: fmt.Sprintf("the result is %d bytes, more than TRP version 1 carries in one frame (%d)", len(r.Result), MaxResult)}
	}
	return &msg.VerbResult{ID: id, Result: r.Result}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

type verbPool struct {
	dial   func() (*daemonConn, error)
	mu     sync.Mutex
	idle   []*daemonConn
	closed bool
}

func newVerbPool(dial func() (*daemonConn, error)) *verbPool { return &verbPool{dial: dial} }

func (p *verbPool) get() (*daemonConn, error) {
	p.mu.Lock()
	if n := len(p.idle); n > 0 {
		d := p.idle[n-1]
		p.idle = p.idle[:n-1]
		p.mu.Unlock()
		return d, nil
	}
	p.mu.Unlock()
	return p.dial()
}

func (p *verbPool) put(d *daemonConn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || len(p.idle) >= maxIdleVerbConns {
		d.close()
		return
	}
	p.idle = append(p.idle, d)
}

func (p *verbPool) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.dropIdle()
}

func (p *verbPool) dropIdle() {
	p.mu.Lock()
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, d := range idle {
		d.close()
	}
}

func (p *verbPool) call(name string, params []byte) *msg.VerbResult {
	d, err := p.get()
	if err != nil {
		return &msg.VerbResult{Error: err.Error()}
	}
	if err := d.request(name, params); err != nil {
		d.close()
		return &msg.VerbResult{Error: err.Error()}
	}
	line, err := d.readLine()
	if err != nil {
		d.close()
		return &msg.VerbResult{Error: "the daemon closed the connection: " + err.Error()}
	}
	p.put(d)
	return verbResult(0, line)
}

func (cs *clientSession) verb(lc *linkConn, v *msg.Verb) {
	var res *msg.VerbResult
	switch {
	case cs.linkOnly:
		res = &msg.VerbResult{Error: trplink.ReasonLinkOnly + ", so the server does not run verbs for it"}
	case cs.token != nil && (strings.HasPrefix(v.Name, "file-") || strings.HasPrefix(v.Name, "transfer-") || v.Name == "drop-files" || v.Name == "open-tree-stream" || v.Name == "open-file-stream"):
		res = &msg.VerbResult{Error: "This token uses the transfer stream. Use tuios cp with the token."}
	case v.Name == "subscribe":
		res = cs.subscribe(lc, v)
	case v.Name == GetVerb && cs.token.streamRefusal(frame.FamilyTransfer) != "":
		res = &msg.VerbResult{Error: cs.token.streamRefusal(frame.FamilyTransfer)}
	case v.Name == GetVerb:
		res = cs.sendFile(lc, v)
	case holdsConnection(v):
		res = &msg.VerbResult{Error: v.Name + " holds the connection open after its reply, and TRP version 1 does not carry it. Use subscribe for events and tuios connect to attach"}
	default:
		res = cs.verbs.call(v.Name, v.Params)
	}
	res.ID = v.ID
	_ = lc.ctl.Send(frame.TypeVerbResult, res.AppendProto(nil))
}

func holdsConnection(v *msg.Verb) bool {
	return tuiosession.VerbHoldsConnectionRaw(v.Name, v.Params)
}

type eventHead struct {
	Seq     uint64 `json:"seq"`
	Type    string `json:"type"`
	Session string `json:"session"`
	Window  string `json:"window"`
	Host    string `json:"host"`
	BootID  string `json:"boot_id"`
	Time    int64  `json:"time"`
}

func (cs *clientSession) subscribe(lc *linkConn, v *msg.Verb) *msg.VerbResult {
	d, err := cs.dial()
	if err != nil {
		return &msg.VerbResult{Error: err.Error()}
	}
	if err := d.request(v.Name, v.Params); err != nil {
		d.close()
		return &msg.VerbResult{Error: err.Error()}
	}
	line, err := d.readLine()
	if err != nil {
		d.close()
		return &msg.VerbResult{Error: "the daemon closed the connection: " + err.Error()}
	}
	res := verbResult(v.ID, line)
	if res.Error != "" {
		d.close()
		return res
	}
	st, err := session.OpenStream(lc.ctx, lc.c, session.StreamOpen{Family: uint32(frame.FamilyEvents), Transfer: v.ID}, nil)
	if err != nil {
		d.close()
		return &msg.VerbResult{Error: "cannot open the events stream: " + err.Error()}
	}
	go func() {
		if _, err := io.Copy(io.Discard, st); err != nil {
			_ = d.conn.Close()
		}
	}()
	go func() {
		defer d.close()
		defer func() { _ = st.Close() }()
		stop := context.AfterFunc(lc.ctx, func() { _ = d.conn.Close() })
		defer stop()
		w := frame.NewWriter(st)
		for {
			line, err := d.readLine()
			if err != nil {
				return
			}
			var h eventHead
			_ = jsonx.Unmarshal(line, &h)
			ev := msg.Event{Seq: h.Seq, Type: h.Type, Session: h.Session, Window: h.Window, Host: h.Host, UnixMS: h.Time / int64(time.Millisecond), JSON: line, BootID: h.BootID}
			if h.Type == tuiosession.EventGap {
				ev.GapReason = h.Type
			}
			if err := w.WriteFrame(frame.TypeEvent, ev.AppendProto(nil)); err != nil {
				return
			}
		}
	}()
	return res
}
