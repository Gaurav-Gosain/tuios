package trpclient

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// GetVerb is the verb that asks the server for a file. It matches
// trpserver.GetVerb.
const GetVerb = "trp.get"

const maxStalls = 8

// Transfer says what a Put or a Get did.
type Transfer struct {
	trplink.Result
	// Starts is the number of times the transfer started.
	Starts int
	// Lost is the number of starts that ended at a lost link.
	Lost int
	// Restarted is true when the receiver threw away the bytes it resumed
	// from, because the whole file did not match the hash.
	Restarted bool
}

// Put copies the local file src to dst on the server, on the paced bulk
// lane. A relative dst is in the home folder of the server user, and a dst
// that names a folder gets the name of src. After a lost link it starts
// again on the new connection, and the server goes on from the bytes it
// kept.
func (c *Client) Put(ctx context.Context, src, dst string, progress trplink.Progress) (Transfer, error) {
	return c.retry(ctx, progress, func(progress trplink.Progress) (trplink.Result, error) {
		conn, _, err := c.waitUp(ctx)
		if err != nil {
			return trplink.Result{}, err
		}
		id := c.nextID.Add(1)
		pacer := session.NewPacer(conn.RTTStats)
		st, err := session.OpenStream(ctx, conn, session.StreamOpen{Family: uint32(frame.FamilyTransfer), Transfer: id}, pacer)
		if err != nil {
			return trplink.Result{}, &trplink.LinkError{Err: err}
		}
		return trplink.SendFile(ctx, st, id, src, dst, progress)
	})
}

// Get copies the file src on the server to the local path dst. A relative
// src is in the home folder of the server user. A dst that names a folder
// gets the name of src. After a lost link it asks again, and goes on from
// the bytes it kept.
func (c *Client) Get(ctx context.Context, src, dst string, progress trplink.Progress) (Transfer, error) {
	return c.retry(ctx, progress, func(progress trplink.Progress) (trplink.Result, error) {
		id := c.nextID.Add(1)
		ch := c.expect(id)
		if _, err := c.call(ctx, GetVerb, map[string]any{"path": src, "transfer": id}, 0); err != nil {
			c.unexpect(id)
			if errors.Is(err, ErrLost) {
				return trplink.Result{}, &trplink.LinkError{Err: err}
			}
			return trplink.Result{}, err
		}
		select {
		case s := <-ch:
			return trplink.ReceiveFile(ctx, s, getTarget(src, dst), progress)
		case <-ctx.Done():
			c.unexpect(id)
			return trplink.Result{}, ctx.Err()
		case <-c.ctx.Done():
			c.unexpect(id)
			return trplink.Result{}, c.lostOrClosed()
		case <-time.After(30 * time.Second):
			c.unexpect(id)
			return trplink.Result{}, &trplink.LinkError{Err: errors.New("the server did not open the transfer stream")}
		}
	})
}

func getTarget(src, dst string) trplink.Resolve {
	return func(*msg.TransferOffer) (string, error) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return trplink.TargetPath(dst, remoteBase(src), wd)
	}
}

func remoteBase(src string) string {
	src = strings.TrimRight(src, `/\`)
	return src[strings.LastIndexAny(src, `/\`)+1:]
}

func (c *Client) retry(ctx context.Context, progress trplink.Progress, try func(trplink.Progress) (trplink.Result, error)) (Transfer, error) {
	var t Transfer
	var best int64 = -1
	stalls := 0
	for {
		t.Starts++
		var reached int64
		res, err := try(func(done, size int64) {
			reached = done
			c.cutAt(done)
			if progress != nil {
				progress(done, size)
			}
		})
		t.Result = res
		if err == nil {
			return t, nil
		}
		if pe, ok := errors.AsType[*trplink.TransferError](err); ok && pe.Restarted {
			t.Restarted = true
		}
		if _, ok := errors.AsType[*trplink.LinkError](err); ok {
			t.Lost++
		}
		if !trplink.Retry(err) || ctx.Err() != nil {
			return t, err
		}
		if reached > best {
			best, stalls = reached, 0
		} else if stalls++; stalls >= maxStalls {
			return t, errfmt.Errorf("the transfer made no progress in %d tries: %w", maxStalls, err)
		}
		c.opts.Logf("trp: the transfer stopped at byte %d, starting again: %v", reached, err)
		select {
		case <-ctx.Done():
			return t, ctx.Err()
		case <-time.After(min(time.Duration(100<<min(stalls, 4))*time.Millisecond, 2*time.Second)):
		}
	}
}

var cutDone atomic.Bool

func (c *Client) cutAt(done int64) {
	v := testknob.String("trp_cut_at")
	if v == "" || cutDone.Load() {
		return
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || done < n || !cutDone.CompareAndSwap(false, true) {
		return
	}
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn != nil {
		c.opts.Logf("trp: cut on purpose at byte %d by the trp_cut_at test knob", done)
		_ = conn.CloseWithError(session.CodeOK, "")
	}
}
