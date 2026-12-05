package trpclient

import (
	"context"
	"errors"
	"os"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// GetVerb is the verb that asks the server for a file. It matches
// trpserver.GetVerb.
const GetVerb = "trp.get"

// Put copies the local file src to dst on the server, on the paced bulk
// lane. A relative dst is in the home folder of the server user, and a dst
// that names a folder gets the name of src.
func (c *Client) Put(ctx context.Context, src, dst string, progress trplink.Progress) error {
	conn, _, err := c.waitUp(ctx)
	if err != nil {
		return err
	}
	id := c.nextID.Add(1)
	pacer := session.NewPacer(conn.RTTStats)
	st, err := session.OpenStream(ctx, conn, session.StreamOpen{Family: uint32(frame.FamilyTransfer), Transfer: id}, pacer)
	if err != nil {
		return err
	}
	return trplink.SendFile(ctx, st, id, src, dst, progress)
}

// Get copies the file src on the server to the local path dst. A relative
// src is in the home folder of the server user. A dst that names a folder
// gets the name of src.
func (c *Client) Get(ctx context.Context, src, dst string, progress trplink.Progress) (string, error) {
	id := c.nextID.Add(1)
	ch := c.expect(id)
	if _, err := c.call(ctx, GetVerb, map[string]any{"path": src, "transfer": id}, 0); err != nil {
		c.unexpect(id)
		return "", err
	}
	select {
	case s := <-ch:
		return trplink.ReceiveFile(ctx, s, func(o *msg.TransferOffer) (string, error) {
			wd, err := os.Getwd()
			if err != nil {
				return "", err
			}
			return trplink.TargetPath(dst, o.Name, wd)
		}, progress)
	case <-ctx.Done():
		c.unexpect(id)
		return "", ctx.Err()
	case <-time.After(30 * time.Second):
		c.unexpect(id)
		return "", errors.New("the server did not open the transfer stream")
	}
}
