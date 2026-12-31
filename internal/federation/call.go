package federation

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const maxResponseLine = 4 << 20

// RemoteError is a remote daemon's error envelope. Its code is the daemon's own
// stable string, reported unchanged so a caller sees what the far side said.
type RemoteError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *RemoteError) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return e.Message + " (" + e.Code + ")"
}

type caller struct {
	rw io.ReadWriteCloser
	br *bufio.Reader

	one    chan struct{}
	broken bool

	mu     sync.Mutex
	nextID int
}

func newCaller(rw io.ReadWriteCloser) *caller {
	return &caller{one: make(chan struct{}, 1), rw: rw, br: bufio.NewReaderSize(rw, 8<<10)}
}

const settleWait = 50 * time.Millisecond

var errCallNotSent = errors.New("federation: the call was not sent")

func (c *caller) call(ctx context.Context, verb string, params any, failed func(error)) (json.RawMessage, error) {
	select {
	case c.one <- struct{}{}:
	case <-ctx.Done():
		return nil, errors.Join(errCallNotSent, ctx.Err())
	}
	release := true
	defer func() {
		if release {
			<-c.one
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(errCallNotSent, err)
	}
	if c.broken {
		return nil, errCallNotSent
	}
	raw, err := c.exchange(ctx, verb, params)
	if _, answered := errors.AsType[*RemoteError](err); err != nil && !answered {
		c.broken = true
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			release = false
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer func() { <-c.one }()
				_ = c.rw.Close()
				if failed != nil {
					failed(err)
				}
			}()
			select {
			case <-done:
			case <-time.After(settleWait):
			}
			return raw, err
		}
		_ = c.rw.Close()
		if failed != nil {
			failed(err)
		}
	}
	return raw, err
}

func (c *caller) exchange(ctx context.Context, verb string, params any) (json.RawMessage, error) {

	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.mu.Unlock()

	req := map[string]any{"id": id, "verb": verb}
	if params != nil {
		req["params"] = params
	}
	line, err := jsonx.Marshal(req)
	if err != nil {
		return nil, errfmt.Errorf("encode request: %w", err)
	}
	line = append(line, '\n')

	type answer struct {
		raw json.RawMessage
		err error
	}
	done := make(chan answer, 1)
	go func() {
		if _, werr := c.rw.Write(line); werr != nil {
			done <- answer{err: werr}
			return
		}
		raw, rerr := c.readResponse(id)
		done <- answer{raw: raw, err: rerr}
	}()

	select {
	case a := <-done:
		return a.raw, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *caller) readResponse(id int) (json.RawMessage, error) {
	line, err := readBoundedLine(c.br, maxResponseLine)
	if err != nil {
		return nil, err
	}
	return decodeResponse(line, id)
}

func decodeResponse(line []byte, id int) (json.RawMessage, error) {
	var resp struct {
		ID     *int            `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *RemoteError    `json:"error"`
	}
	if err := jsonx.Unmarshal(line, &resp); err != nil {
		return nil, errfmt.Errorf("decode response: %w", err)
	}
	if resp.ID != nil && *resp.ID != id {
		return nil, errfmt.Errorf("the host replied to call %d instead of %d. Check the host connection", *resp.ID, id)
	}
	if resp.Error != nil {
		return nil, resp.Error
	}
	return resp.Result, nil
}

// ErrResponseTooLarge reports a response line past maxResponseLine.
var ErrResponseTooLarge = errors.New("federation: the remote daemon sent an oversized response")

func readBoundedLine(br *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := br.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > limit {
			return nil, ErrResponseTooLarge
		}
		if err == nil {
			return buf, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if len(buf) > 0 && errors.Is(err, io.EOF) {
			return buf, nil
		}
		return nil, err
	}
}
