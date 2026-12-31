package trpclient

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
)

const maxRequestLine = 12 << 20

// VerbConn returns a connection that speaks the line JSON verb protocol of
// the local socket, carried over TRP: one request line in, one answer line
// out, and the event lines after a subscribe. Code that drives a daemon on a
// net.Conn, such as the verb client of tuios, works on it unchanged.
func (c *Client) VerbConn() net.Conn {
	local, remote := net.Pipe()
	go c.serveVerbConn(remote)
	return local
}

type lineRequest struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Verb   string          `json:"verb"`
	Params json.RawMessage `json:"params,omitempty"`
}

type lineError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    any    `json:"hint,omitempty"`
}

func (c *Client) serveVerbConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	br := bufio.NewReaderSize(conn, 64<<10)
	enc := json.NewEncoder(conn)
	for {
		line, err := readRequestLine(br)
		if err != nil {
			return
		}
		var req lineRequest
		if err := jsonx.Unmarshal(line, &req); err != nil || req.Verb == "" {
			_ = enc.Encode(map[string]any{"id": req.ID, "error": lineError{Code: tuiosession.ErrVerbInvalidRequest, Message: "a request is one JSON object with a verb"}})
			continue
		}
		if req.Verb == "subscribe" {
			c.streamEvents(conn, enc, req)
			return
		}
		res, err := c.call(c.ctx, req.Verb, req.Params, 0)
		if err := enc.Encode(answer(req.ID, res, err)); err != nil {
			return
		}
	}
}

func answer(id json.RawMessage, res json.RawMessage, err error) map[string]any {
	out := map[string]any{}
	if len(id) > 0 {
		out["id"] = id
	}
	if err == nil {
		out["result"] = res
		return out
	}
	e := lineError{Code: "transport", Message: err.Error()}
	if ce, ok := errors.AsType[*tuiosession.VerbCallError](err); ok {
		e.Code, e.Message = ce.Code, ce.Message
		if ce.Hint != nil {
			e.Hint = ce.Hint
		}
	}
	out["error"] = e
	return out
}

func (c *Client) streamEvents(conn net.Conn, enc *json.Encoder, req lineRequest) {
	ev, err := c.Subscribe(req.Params)
	if err != nil {
		_ = enc.Encode(answer(req.ID, nil, err))
		return
	}
	go func() {
		_, _ = io.Copy(io.Discard, conn)
		_ = ev.Close()
	}()
	if err := enc.Encode(answer(req.ID, ev.Result, nil)); err != nil {
		return
	}
	for {
		line, err := ev.Next()
		if err != nil {
			return
		}
		_ = conn.SetWriteDeadline(time.Now().Add(time.Minute))
		if _, err := conn.Write(append(line, '\n')); err != nil {
			return
		}
	}
}

func readRequestLine(br *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := br.ReadSlice('\n')
		line = append(line, part...)
		if err == nil {
			return line, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
		if len(line) > maxRequestLine {
			return nil, errors.New("a request line is over 12 MiB")
		}
	}
}
