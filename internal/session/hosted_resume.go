package session

import (
	"net"
	"time"
)

const hostedRingSize = 64 * 1024

func (hp *hostedPane) start() {
	hp.startOnce.Do(func() {
		pumped := make(chan struct{})
		go func() {
			if hp.cmd != nil {
				_ = hp.cmd.Wait()
			}
			if hp.exited != nil {
				close(hp.exited)
			}
			select {
			case <-pumped:
			case <-time.After(hostedDrainWait):
			}
			hp.close()
		}()
		go func() {
			defer close(pumped)
			hp.pump()
		}()
		releaseSlave(hp.pty)
	})
}

const hostedDrainWait = time.Second

func (hp *hostedPane) pump() {
	buf := make([]byte, 32*1024)
	out := hp.deliver
	var filter *kittyLinkFilter
	if hp.kittyLink != nil {
		filter = &kittyLinkFilter{deliver: hp.deliver, handle: hp.kittyFileCommand, refuse: hp.kittyRefuseParts}
		out = filter.feed
	}
	for {
		n, err := hp.pty.Read(buf)
		if n > 0 {
			out(buf[:n])
			hp.keepWinsize()
		}
		if err != nil {
			if filter != nil {
				filter.flush()
			}
			hp.close()
			return
		}
	}
}

func (hp *hostedPane) deliver(chunk []byte) {
	hp.out.Lock()
	hp.ring = append(hp.ring, chunk...)
	if over := len(hp.ring) - hostedRingSize; over > 0 {
		hp.ring = append(hp.ring[:0], hp.ring[over:]...)
	}
	hp.outSeq += int64(len(chunk))
	hp.connMu.Lock()
	c := hp.conn
	if hp.pending {
		c = nil
	}
	hp.connMu.Unlock()
	var err error
	if c != nil {
		_, err = c.Write(chunk)
	}
	hp.out.Unlock()
	if err != nil {
		hp.detach(c)
	}
}

func (hp *hostedPane) replayFromLocked(from int64) ([]byte, bool) {
	start := hp.outSeq - int64(len(hp.ring))
	if from < start || from > hp.outSeq {
		return hp.ring, from != hp.outSeq
	}
	return hp.ring[from-start:], false
}

func (hp *hostedPane) attach(c net.Conn, from int64) bool {
	start, _, ok := hp.beginAttach(c, from, false)
	return ok && hp.finishAttach(c, start)
}

func (hp *hostedPane) beginAttach(c net.Conn, offset int64, initial bool) (start int64, gap, ok bool) {
	hp.connMu.Lock()
	if hp.closed || initial && (hp.conn != nil || hp.orphan != nil) {
		hp.connMu.Unlock()
		return 0, false, false
	}
	old := hp.conn
	hp.conn = c
	hp.pending = true
	if hp.orphan != nil {
		hp.orphan.Stop()
		hp.orphan = nil
	}
	hp.connMu.Unlock()
	if old != nil {
		_ = old.Close()
	}

	hp.out.Lock()
	hp.connMu.Lock()
	ok = !hp.closed && hp.conn == c
	hp.connMu.Unlock()
	if !ok {
		hp.out.Unlock()
		return 0, false, false
	}
	replay, gap := hp.replayFromLocked(offset)
	return hp.outSeq - int64(len(replay)), gap, true
}

func (hp *hostedPane) finishAttach(c net.Conn, from int64) bool {
	hp.connMu.Lock()
	ok := !hp.closed && hp.conn == c
	if ok {
		hp.pending = false
	}
	hp.connMu.Unlock()
	if !ok {
		hp.out.Unlock()
		return false
	}
	replay, _ := hp.replayFromLocked(from)
	if len(replay) > 0 {
		if _, err := c.Write(replay); err != nil {
			hp.out.Unlock()
			hp.detach(c)
			return false
		}
	}
	hp.out.Unlock()
	hp.start()
	return true
}

func (hp *hostedPane) detach(c net.Conn) {
	_ = c.Close()
	hp.releaseConn(c)
}

func (hp *hostedPane) releaseConn(c net.Conn) {
	hp.connMu.Lock()
	if hp.conn != c {
		hp.connMu.Unlock()
		return
	}
	hp.conn = nil
	hp.pending = false
	if hp.closed {
		hp.connMu.Unlock()
		return
	}
	if hp.grace <= 0 {
		hp.closed = true
		hp.connMu.Unlock()
		hp.close()
		return
	}
	if hp.orphan == nil {
		grace := hp.grace
		var timer *time.Timer
		timer = time.AfterFunc(grace, func() {
			hp.connMu.Lock()
			still := hp.orphan == timer && hp.conn == nil && !hp.closed
			if still {
				hp.closed = true
			}
			hp.connMu.Unlock()
			if still {
				LogBasic("Pane %s ended: its owner did not come back within %s", shortID(hp.id), grace)
				hp.close()
			}
		})
		hp.orphan = timer
		LogBasic("Pane %s lost its owner's connection and waits %s to be reattached", shortID(hp.id), grace)
	}
	hp.connMu.Unlock()
}

func (hp *hostedPane) ended() bool {
	hp.connMu.Lock()
	defer hp.connMu.Unlock()
	return hp.closed
}

func (hp *hostedPane) end() {
	hp.connMu.Lock()
	hp.closed = true
	hp.connMu.Unlock()
	hp.close()
}
