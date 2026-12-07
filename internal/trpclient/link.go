package trpclient

import (
	"bufio"
	"context"
	"errors"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// Link is one host link of tuios on a TRP link stream. Its bytes are the
// ones tuios stdio-proxy reads and writes on the far machine.
type Link struct {
	st transport.Stream
	r  *bufio.Reader
}

// OpenLink opens a link stream. It fails when the server does not serve
// host links, such as a server from before the link family.
func (c *Client) OpenLink(ctx context.Context) (*Link, error) {
	conn, _, err := c.waitUp(ctx)
	if err != nil {
		return nil, err
	}
	st, err := session.OpenStream(ctx, conn, session.StreamOpen{Family: uint32(frame.FamilyLink)}, nil)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { st.Abort(session.CodeOK) })
	defer stop()
	r := bufio.NewReader(st)
	first, err := r.Peek(1)
	if err != nil {
		st.Abort(session.CodeOK)
		return nil, errfmt.Errorf("the TRP server at %s ended the host link before it began: %w", c.opts.Addr, err)
	}
	if frame.Type(first[0]) == frame.TypeError {
		fr := frame.NewReader(r)
		f, ferr := fr.Next()
		why := "it refused the stream"
		if ferr == nil {
			var e msg.Error
			if e.Unmarshal(f.Body) == nil && e.Message != "" {
				why = e.Message
			}
		}
		_ = st.Close()
		return nil, errfmt.Errorf("the TRP server at %s cannot serve host links: %s. Update tuios there", c.opts.Addr, why)
	}
	return &Link{st: st, r: r}, nil
}

func (l *Link) Read(p []byte) (int, error)  { return l.r.Read(p) }
func (l *Link) Write(p []byte) (int, error) { return l.st.Write(p) }

// Close ends the link stream.
func (l *Link) Close() error {
	err := l.st.Close()
	l.st.Abort(session.CodeOK)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
