package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

// SocketEnv names the environment variable that holds the socket path an
// app listens on. tuios sets it in each pane.
const SocketEnv = "TUIOS_UI_SOCKET"

// Request is one line a client sends: {"op":"snapshot"} or
// {"op":"act","steps":[...]}. Text asks for the tree as plain text too.
type Request struct {
	Op    string `json:"op"`
	Steps []Step `json:"steps,omitempty"`
	Text  bool   `json:"text,omitempty"`
}

// Response is the line the app sends back.
type Response struct {
	OK      bool     `json:"ok"`
	Error   string   `json:"error,omitempty"`
	Changes []Change `json:"changes,omitempty"`
	Tree    *Tree    `json:"tree,omitempty"`
	Text    string   `json:"text,omitempty"`
}

// Listen opens a Unix socket at path that only this user can use. It makes
// the directory when it is missing and removes a stale socket. It refuses a
// directory that another user owns or that others can enter, because a
// socket there is open to them.
func Listen(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := private(dir); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
		_ = os.Remove(path)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// ListenEnv listens on the socket SocketEnv names and serves l on it in the
// background. It returns nil and no error when the variable is not set.
func ListenEnv(l *Link) (io.Closer, error) {
	path := os.Getenv(SocketEnv)
	if path == "" {
		return nil, nil
	}
	ln, err := Listen(path)
	if err != nil {
		return nil, err
	}
	go func() { _ = l.Serve(ln) }()
	return ln, nil
}

// Serve answers requests on ln until it closes. Each connection carries one
// JSON request per line and gets one JSON response per line.
func (l *Link) Serve(ln net.Listener) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go l.conn(c)
	}
}

func (l *Link) conn(c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	enc := json.NewEncoder(c)
	for sc.Scan() {
		var req Request
		var resp Response
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			resp.Error = "the request is not JSON: " + err.Error()
		} else {
			resp = l.Handle(context.Background(), req)
		}
		_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if enc.Encode(resp) != nil {
			return
		}
	}
}

// Handle answers one request.
func (l *Link) Handle(ctx context.Context, req Request) Response {
	var resp Response
	var t Tree
	var err error
	switch req.Op {
	case "snapshot":
		t, err = l.Snapshot(ctx)
	case "act":
		var r Result
		r, err = l.Act(ctx, req.Steps)
		t, resp.Changes = r.Tree, r.Changes
	default:
		err = errors.New("unknown op: use snapshot or act")
	}
	if err != nil {
		resp.Error = err.Error()
	}
	if t.W > 0 {
		resp.Tree = &t
		if req.Text {
			resp.Text = t.Text()
		}
	}
	resp.OK = err == nil
	return resp
}

// Client talks to an app's socket.
type Client struct {
	c   net.Conn
	sc  *bufio.Scanner
	enc *json.Encoder
}

// Dial connects to the socket at path.
func Dial(path string) (*Client, error) {
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	return &Client{c: c, sc: sc, enc: json.NewEncoder(c)}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.c.Close() }

// Do sends req and reads the response. A response that is not OK comes
// back with its error too.
func (c *Client) Do(req Request) (Response, error) {
	if err := c.enc.Encode(req); err != nil {
		return Response{}, err
	}
	if !c.sc.Scan() {
		if err := c.sc.Err(); err != nil {
			return Response{}, err
		}
		return Response{}, io.ErrUnexpectedEOF
	}
	var resp Response
	if err := json.Unmarshal(c.sc.Bytes(), &resp); err != nil {
		return Response{}, err
	}
	if !resp.OK {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}
