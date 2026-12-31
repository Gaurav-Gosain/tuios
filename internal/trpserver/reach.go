package trpserver

import (
	"context"
	"sync/atomic"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/reach"
)

type meeting struct {
	m        *reach.Meeting
	offering atomic.Bool
}

func (t *meeting) paths(ctx context.Context, pc *reach.PathConn, lc *linkConn, body []byte) error {
	if _, relayed := lc.c.RemoteAddr().(reach.NodeAddr); !relayed || pc == nil {
		return nil
	}
	if t.m == nil {
		m, err := pc.Meet(lc.c, false)
		if err != nil {
			return nil
		}
		t.m = m
	}
	if err := t.m.Answer(body); err != nil {
		return err
	}
	if !t.offering.CompareAndSwap(false, true) {
		return nil
	}
	go func() {
		defer t.offering.Store(false)
		if out, err := t.m.Offer(ctx); err == nil {
			_ = lc.ctl.Send(frame.TypePaths, out)
		}
	}()
	return nil
}

func (t *meeting) end() {
	if t.m != nil {
		t.m.End()
	}
}
