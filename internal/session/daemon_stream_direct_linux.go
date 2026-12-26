//go:build linux

package session

import (
	"encoding/binary"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const directSendMax = 1024

func installDirectSend(cs *connState, sub *ptySubscriber) {
	sc, ok := cs.conn.(syscall.Conn)
	if !ok {
		return
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return
	}
	fn := func(ptyID string, data []byte) bool {
		if len(data) == 0 || len(data) > directSendMax || sub.gapped.Load() || sub.lagged.Load() || sub.gfxHold.Load() || sub.isAwayPaused() || sub.awaySkipped.Load() {
			return false
		}
		if !sub.directState.CompareAndSwap(0, 1) {
			return false
		}
		defer sub.directState.Store(0)
		if sub.out.Len() > 0 || sub.gapped.Load() || sub.lagged.Load() || sub.gfxHold.Load() || sub.isAwayPaused() || sub.awaySkipped.Load() {
			return false
		}
		if !cs.sendMu.TryLock() {
			return false
		}
		defer cs.sendMu.Unlock()

		var stackBuf [ptyFrameHeaderLen + directSendMax]byte
		frame := stackBuf[:ptyFrameHeaderLen+len(data)]
		binary.BigEndian.PutUint32(frame, uint32(2+36+len(data)))
		frame[4], frame[5] = byte(MsgPTYOutput), wireCodecGob
		clear(frame[6:ptyFrameHeaderLen])
		copy(frame[6:ptyFrameHeaderLen], ptyID)
		copy(frame[ptyFrameHeaderLen:], data)

		var wrote int
		var werr error
		cerr := rc.Control(func(fd uintptr) {
			for {
				n, err := unix.Write(int(fd), frame)
				if err == unix.EINTR {
					continue
				}
				wrote, werr = n, err
				return
			}
		})
		if cerr != nil {
			cs.drop()
			return true
		}
		if werr == nil && wrote == len(frame) {
			return true
		}
		if wrote <= 0 && (werr == unix.EAGAIN || werr == unix.EWOULDBLOCK) {
			return false
		}
		if wrote > 0 && wrote < len(frame) {
			_ = cs.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := cs.conn.Write(frame[wrote:]); err != nil {
				cs.drop()
			}
			return true
		}
		cs.drop()
		return true
	}
	sub.directSend.Store(&fn)
}

func detachDirectSend(sub *ptySubscriber) {
	sub.directSend.Store(nil)
	for sub.directState.Load() == 1 {
		runtime.Gosched()
	}
}
