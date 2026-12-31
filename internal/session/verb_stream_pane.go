package session

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	paneFrameSnap     = 'S'
	paneFrameOutput   = 'O'
	paneFrameResize   = 'R'
	paneFrameError    = 'E'
	paneFrameExit     = 'X'
	paneFrameInput    = 'I'
	paneFrameLease    = 'L'
	paneFrameViewer   = 'V'
	paneFrameShown    = 'F'
	paneFrameInputAt  = 'J'
	paneFrameActivity = 'A'
)

const (
	paneStreamScrollback = 500
	paneFrameHeader      = 5
	maxPaneInputFrame    = largeFrame
	maxPaneOutputFrame   = 256 << 10
	outputBatch          = 4 * time.Millisecond
	maxLeaseDim          = 4096
	paneInputBytes       = 4 * maxPaneInputFrame
	paneInputFrames      = 4096
	snapCellBytes        = 160
)

var paneLeaseTTL = 30 * time.Second

var errPaneStreamGone = errors.New("pane stream connection gone")

type paneStream struct {
	d            *Daemon
	cs           *connState
	sess         *Session
	window       string
	pty          *PTY
	ptyPtr       atomic.Pointer[PTY]
	subID        string
	sub          *ptySubscriber
	pos          int64
	sentTo       int64
	cols         int
	rows         int
	snap         *TerminalState
	snapFirst    int64
	snapIDs      bool
	images       bool
	gfx          paneGraphics
	imageCell    [2]int
	rowIDs       bool
	fit          bool
	yield        bool
	repaint      bool
	keep         bool
	viewer       bool
	owner        string
	cellW, cellH int
	shown        byte
	shownSess    *Session
	hidden       atomic.Bool
	shownWake    chan struct{}
	leaseWake    chan struct{}
	rightsCh     <-chan struct{}
	resizeSeq    uint64
	viewerReport ViewerReport
	viewerSess   *Session
	leaseMu      sync.Mutex
	leased       bool
	leaseCols    int
	leaseRows    int
	closed       bool
	leaseAt      int64
	done         sync.Once
	admitMu      sync.Mutex
	in           paneInput
	snapRelease  func()
}

func (d *Daemon) verbStreamPane(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session    string        `json:"session"`
		Window     string        `json:"window"`
		FromSeq    *int64        `json:"from_seq"`
		BootID     string        `json:"boot_id"`
		LeaseCols  int           `json:"lease_cols"`
		LeaseRows  int           `json:"lease_rows"`
		SessionID  string        `json:"session_id"`
		Fit        bool          `json:"fit"`
		Yield      bool          `json:"yield"`
		Repaint    bool          `json:"repaint_on_resize"`
		CellWidth  int           `json:"cell_width"`
		CellHeight int           `json:"cell_height"`
		Viewer     *ViewerReport `json:"viewer"`
		RowIDs     bool          `json:"row_ids"`
		Images     bool          `json:"images"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if cs == nil {
		return nil, newVerbError(ErrVerbForbidden, "stream-pane needs a connection")
	}
	if p.Window == "" {
		return nil, invalidParam("window", "stream-pane needs window: the id or name of the pane to stream.")
	}
	if verr := checkLeaseSize(p.LeaseCols, p.LeaseRows); verr != nil {
		return nil, verr
	}
	var sess *Session
	if p.SessionID != "" {
		if sess = d.manager.GetSessionByID(p.SessionID); sess == nil {
			return nil, newVerbError(ErrVerbSessionNotFound, "no session has id "+p.SessionID)
		}
	} else {
		var verr *verbError
		if sess, verr = d.resolveVerbSession(cs, p.Session); verr != nil {
			return nil, verr
		}
	}
	pty, err := d.resolvePTYForTarget(sess, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	state := sess.GetState()
	idx, err := findWindowStateIndex(state.Windows, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	win := state.Windows[idx]
	_, rightsCh := d.manager.rights.watch()
	ps := &paneStream{d: d, cs: cs, sess: sess, window: win.ID, subID: cs.clientID,
		fit: p.Fit || p.Yield, yield: p.Yield, repaint: p.Repaint, rowIDs: p.RowIDs, images: p.Images, keep: p.Yield && cs.peerUIDOK && !cs.viaLink, cellW: min(max(p.CellWidth, 0), maxLeaseDim), cellH: min(max(p.CellHeight, 0), maxLeaseDim), shownWake: make(chan struct{}, 1), leaseWake: make(chan struct{}, 1), rightsCh: rightsCh, owner: d.viewerOwner(cs, p.Yield)}
	ps.ptyPtr.Store(pty)
	if p.LeaseCols > 0 {
		if verr := ps.admitLease(p.LeaseCols, p.LeaseRows); verr != nil {
			return nil, verr
		}
	}

	defer func() { ps.sentTo = ps.pos }()
	boot := d.bootID()
	mode := "snapshot"
	if p.FromSeq != nil && *p.FromSeq >= 0 && p.BootID != "" && p.BootID == boot {
		if ps.images && pty.namedPicturesSince(*p.FromSeq) {
			mode = "snapshot"
		} else if sub, ok := pty.subscribeAt(ps.subID, *p.FromSeq, false); ok {
			mode = "resume"
			ps.setSub(sub)
			ps.pos = *p.FromSeq
			ps.cols, ps.rows = pty.sizeAt(ps.pos)
			ps.resizeSeq = pty.resizeSeq.Load()
		}
	}
	snapshot := ps.sub == nil
	if p.LeaseCols > 0 && snapshot {
		if err := ps.setLease(p.LeaseCols, p.LeaseRows, true); err != nil {
			ps.close()
			return nil, newVerbError(ErrVerbInternal, "could not resize the pane: "+err.Error())
		}
		ps.currentPTY().waitTerminalSize(leaseSettleWait)
	}
	if snapshot {
		_ = ps.currentPTY().flushVT(ps.d.ctx)
		if verr := ps.snapshotSubscribe(); verr != nil {
			ps.close()
			return nil, verr
		}
	}
	if p.LeaseCols > 0 && !snapshot {
		if err := ps.setLease(p.LeaseCols, p.LeaseRows, false); err != nil {
			ps.close()
			return nil, newVerbError(ErrVerbInternal, "could not resize the pane: "+err.Error())
		}
	}

	if p.Viewer != nil {
		ps.viewer = true
		ps.viewerReport, ps.viewerSess = *p.Viewer, sess
		sess.addViewer(ps.subID, ps.window, *p.Viewer)
		d.rexViewersChanged(*p.Viewer)
	}

	title := pty.Title()
	if title == "" {
		title = win.CustomName
	}
	if title == "" {
		title = win.Title
	}
	LogBasic("Client %s streams pane %s (%s at %d)", cs.clientID, shortWindowID(win.ID), mode, ps.pos)
	cs.replyFailed = ps.close
	cs.takeover = func(br *bufio.Reader) { ps.run(br) }
	return map[string]any{
		"type":          "pane_stream",
		"mode":          mode,
		"seq":           ps.pos,
		"cols":          ps.cols,
		"rows":          ps.rows,
		"boot_id":       boot,
		"input_offsets": true,
		"activity":      true,
		"session":       sess.Name(),
		"session_id":    sess.ID,
		"window":        win.ID,
		"title":         title,
	}, nil
}

func (d *Daemon) bootID() string {
	if d.events == nil {
		return ""
	}
	return d.events.bootIdentity()
}

func checkLeaseSize(cols, rows int) *verbError {
	if cols == 0 && rows == 0 {
		return nil
	}
	if cols < 1 || rows < 1 || cols > maxLeaseDim || rows > maxLeaseDim {
		return invalidParam("lease_cols", "lease_cols and lease_rows must both be between 1 and "+strconv.Itoa(maxLeaseDim)+", or both 0.")
	}
	return nil
}

func (ps *paneStream) setSub(sub *ptySubscriber) {
	sub.noPace.Store(true)
	if ps.images {
		sub.readsPictures(ps.d, ps.cs)
	}
	ps.sub = sub
}

func (ps *paneStream) currentPTY() *PTY {
	if p := ps.ptyPtr.Load(); p != nil {
		return p
	}
	return ps.pty
}

func (ps *paneStream) followReplacement(old *PTY) (*PTY, error) {
	if old == nil || !old.replaced.Load() {
		return nil, nil
	}
	home := ps.home()
	if home == nil {
		return nil, nil
	}
	win, ok := findWindowState(home.GetState(), ps.window)
	if !ok {
		return nil, nil
	}
	fresh := home.GetPTY(win.PTYID)
	if fresh == nil || fresh == old {
		return nil, nil
	}
	if ps.sub != nil {
		old.unsubscribeSub(ps.subID, ps.sub)
		ps.sub = nil
	}
	ps.ptyPtr.Store(fresh)
	ps.leaseMu.Lock()
	leased, cols, rows := ps.leased && !ps.closed, ps.leaseCols, ps.leaseRows
	ps.leaseMu.Unlock()
	if leased && cols > 0 && rows > 0 {
		_ = ps.setLease(cols, rows, true)
	}
	_ = fresh.flushVT(ps.d.ctx)
	if verr := ps.snapshotSubscribe(); verr != nil {
		return nil, ps.exitReason()
	}
	if err := ps.writeSnap(); err != nil {
		return nil, err
	}
	return fresh, nil
}

func (ps *paneStream) snapshotSubscribe() *verbError {
	pty := ps.currentPTY()
	w, h := pty.Size()
	release, ok := ps.d.readBudgetFor(ps.cs).acquire(int64(paneStreamScrollback+h)*int64(w)*snapCellBytes, readBudgetWait)
	if !ok {
		return newVerbError(ErrVerbBusy, "the daemon has no memory free for a snapshot of the pane now. Nothing was sent. Try again in a few seconds")
	}
	for attempt := 0; ; attempt++ {
		rseq := pty.resizeSeq.Load()
		st, first, ids, gfx := pty.streamState(paneStreamScrollback, ps.images)
		if st == nil {
			release()
			return newVerbError(ErrVerbInternal, "the pane has no terminal to stream")
		}
		sub, ok := pty.subscribeAt(ps.subID, st.Seq, true)
		if !ok && attempt >= 20 {
			LogBasic("Pane %s floods faster than a snapshot is taken; the stream starts at the ring", shortWindowID(ps.window))
			sub, ok = pty.subscribeSub(ps.subID, st.Seq, true), true
		}
		if ok && sub != nil {
			pictures, room := ps.d.readBudgetFor(ps.cs).acquire(gfx.size(), readBudgetWait)
			if !room {
				pty.unsubscribeSub(ps.subID, sub)
				release()
				return newVerbError(ErrVerbBusy, "the daemon has no memory free for the pictures of the pane now. Nothing was sent. Try again in a few seconds")
			}
			ps.setSub(sub)
			ps.snap, ps.snapRelease = st, func() {
				release()
				pictures()
			}
			ps.snapFirst, ps.snapIDs, ps.gfx = first, ids, gfx
			ps.pos = st.Seq
			ps.cols, ps.rows = st.Width, st.Height
			ps.resizeSeq = rseq
			return nil
		}
		if pty.ctx.Err() != nil {
			release()
			return newVerbError(ErrVerbUnknownPane, "the pane closed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

const linkLeaseLinger = 15 * time.Second

const leaseSettleWait = 500 * time.Millisecond

func (p *PTY) waitTerminalSize(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		p.terminalMu.RLock()
		done := p.terminal == nil || (p.terminal.Width() == p.width && p.terminal.Height() == p.height)
		p.terminalMu.RUnlock()
		if done || p.ctx.Err() != nil || time.Now().After(deadline) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (ps *paneStream) close() {
	ps.done.Do(func() {
		pty := ps.currentPTY()
		if ps.sub != nil {
			pty.unsubscribeSub(ps.subID, ps.sub)
		}
		ps.leaseMu.Lock()
		if ps.leased && ps.cs.viaLink && !ps.cs.linkClosedOnPurposeNow() {
			holder := ps.subID
			time.AfterFunc(linkLeaseLinger, func() { _ = pty.SetLease(holder, 0, 0) })
		} else if ps.leased {
			_ = pty.SetLease(ps.subID, 0, 0)
		}
		if ps.viewer && ps.viewerSess != nil {
			ps.viewerSess.removeViewer(ps.subID)
			ps.d.rexViewersChanged(ps.viewerReport)
		}
		ps.setShownLocked(0)
		ps.leased, ps.closed = false, true
		ps.leaseMu.Unlock()
		ps.in.close()
		ps.dropSnap()
		LogBasic("Client %s stopped streaming pane %s", ps.cs.clientID, shortWindowID(ps.window))
	})
}

func (ps *paneStream) run(br *bufio.Reader) {
	defer ps.close()
	go ps.writeInput()
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		ps.readClient(br)
	}()
	if ps.snap != nil {
		if err := ps.writeSnap(); err != nil {
			return
		}
	}
	err := ps.stream(gone)
	if err == nil {
		return
	}
	if exit, ok := errors.AsType[*paneExit](err); ok {
		_ = ps.writeFrame(paneFrameExit, []byte(exit.reason))
		_ = ps.cs.conn.Close()
	}
}

type paneExit struct{ reason string }

func (e *paneExit) Error() string { return e.reason }

func (ps *paneStream) exitReason() *paneExit {
	pty := ps.currentPTY()
	if pty.closedLive.Load() {
		return &paneExit{reason: "closed"}
	}
	if code, exited := pty.ExitStatus(); exited {
		if sig := pty.ExitSignal(); sig > 0 {
			return &paneExit{reason: "killed " + strconv.Itoa(sig)}
		}
		return &paneExit{reason: "exited " + strconv.Itoa(code)}
	}
	return &paneExit{reason: "closed"}
}

func (ps *paneStream) stream(gone <-chan struct{}) error {
	var out []byte
	var sent time.Time
	held := false
	batch := time.NewTimer(outputBatch)
	batch.Stop()
	defer batch.Stop()

	trim := time.NewTimer(time.Hour)
	trim.Stop()
	defer trim.Stop()
	trimArmed := false

	leaseTimer := time.NewTimer(time.Hour)
	leaseTimer.Stop()
	defer leaseTimer.Stop()
	leaseArmed := false
	armLease := func() {
		ps.leaseMu.Lock()
		active := ps.leased && !ps.closed && !ps.keep
		at := ps.leaseAt
		ps.leaseMu.Unlock()
		if !active {
			if leaseArmed {
				if !leaseTimer.Stop() {
					select {
					case <-leaseTimer.C:
					default:
					}
				}
				leaseArmed = false
			}
			return
		}
		rem := time.Until(time.Unix(0, at).Add(paneLeaseTTL))
		if rem < time.Millisecond {
			rem = time.Millisecond
		}
		if leaseArmed && !leaseTimer.Stop() {
			select {
			case <-leaseTimer.C:
			default:
			}
		}
		leaseTimer.Reset(rem)
		leaseArmed = true
	}
	armLease()

	exitCh := ps.currentPTY().exitedChan()
	ptyExited := false
	exitTimer := time.NewTimer(time.Hour)
	exitTimer.Stop()
	defer exitTimer.Stop()
	exitArmed := false
	armExit := func() {
		if exitArmed && !exitTimer.Stop() {
			select {
			case <-exitTimer.C:
			default:
			}
		}
		exitTimer.Reset(2 * time.Second)
		exitArmed = true
	}

	rightsCh := ps.rightsCh
	if rightsCh == nil {
		_, rightsCh = ps.d.manager.rights.watch()
	}
	lastRecheck := time.Now()
	scoped := ps.cs.viaLink || ps.cs.scope.Load() != nil || ps.cs.paneView.Load() != nil

	flush := func() error {
		if held {
			held = false
			if !batch.Stop() {
				select {
				case <-batch.C:
				default:
				}
			}
		}
		if len(out) == 0 {
			return nil
		}
		err := ps.writeSeqFrame(paneFrameOutput, ps.pos, out)
		out = out[:0]
		sent = time.Now()
		return err
	}
	take := func(c ptyChunk) error {
		if c.isResize() {
			if err := flush(); err != nil {
				return err
			}
			if c.width == ps.cols && c.height == ps.rows {
				return nil
			}
			ps.cols, ps.rows = c.width, c.height
			ps.resizeSeq = ps.currentPTY().resizeSeq.Load()
			if ps.repaint {
				return ps.resnap()
			}
			if err := ps.writeCell(); err != nil {
				return err
			}
			return ps.writeResize()
		}
		pic, end := c.pic, c.end
		if c.frame != nil {
			pic, end = c.frame.pic, c.frame.end
		}
		if pic != nil {
			if err := flush(); err != nil {
				return err
			}
			return ps.writePicture(c, pic, end)
		}
		data := takeChunk(nil, c, ps.sub)
		ps.currentPTY().wakePacer()
		if end == 0 {
			end = ps.pos + int64(len(data))
		}
		if end <= ps.pos {
			return nil
		}
		if start := end - int64(len(data)); start < ps.pos {
			data = data[ps.pos-start:]
		}
		ps.pos = end
		out = append(out, data...)
		if len(out) >= maxPaneOutputFrame {
			return flush()
		}
		return nil
	}

	pauseHidden := func() error {
		cur := ps.currentPTY()
		releaseTerminal := sync.OnceFunc(cur.holdHiddenTerminal())
		defer releaseTerminal()
		if held {
			held = false
			if !batch.Stop() {
				select {
				case <-batch.C:
				default:
				}
			}
		}
		dropped := len(out) > 0
		out = out[:0]
		if trimArmed {
			if !trim.Stop() {
				select {
				case <-trim.C:
				default:
				}
			}
			trimArmed = false
		}
		if ps.sub != nil {
			if ps.sub.out.Len() > 0 {
				dropped = true
			}
			cur.unsubscribeSub(ps.subID, ps.sub)
			ps.sub = nil
		}
		needsSnapshot := func() bool {
			w, h := cur.Size()
			return dropped || cur.outputSeqNow() != ps.pos || w != ps.cols || h != ps.rows || cur.resizeSeq.Load() != ps.resizeSeq
		}
		finishHidden := func() error {
			if needsSnapshot() {
				if err := ps.writeFinalSnap(releaseTerminal); err != nil {
					return err
				}
			}
			return ps.exitReason()
		}
		for ps.hidden.Load() {
			var leaseC <-chan time.Time
			if leaseArmed {
				leaseC = leaseTimer.C
			}
			var exitTC <-chan time.Time
			if exitArmed {
				exitTC = exitTimer.C
			}
			select {
			case <-gone:
				return nil
			case <-ps.cs.done:
				return nil
			case <-ps.d.ctx.Done():
				return &paneExit{reason: "the daemon stopped"}
			case <-ps.shownWake:
			case <-rightsCh:
				_, rightsCh = ps.d.manager.rights.watch()
				lastRecheck = time.Now()
				if verr := ps.recheck(); verr != nil {
					ps.in.discard()
					return &paneExit{reason: "refused: " + verr.Message}
				}
			case <-ps.leaseWake:
				armLease()
			case <-leaseC:
				leaseArmed = false
				ps.expireLease()
				armLease()
			case <-exitCh:
				exitCh = nil
				ptyExited = true
				armExit()
			case <-exitTC:
				exitArmed = false
				if cur.IsExited() {
					if fresh, err := ps.followReplacement(cur); fresh != nil || err != nil {
						if err != nil {
							return err
						}
						cur = fresh
						exitCh = cur.exitedChan()
						ptyExited = false
						continue
					}
					if scoped {
						lastRecheck = time.Now()
						if verr := ps.recheck(); verr != nil {
							ps.in.discard()
							return &paneExit{reason: "refused: " + verr.Message}
						}
					}
					return finishHidden()
				}
			}
		}
		if scoped {
			lastRecheck = time.Now()
			if verr := ps.recheck(); verr != nil {
				ps.in.discard()
				return &paneExit{reason: "refused: " + verr.Message}
			}
		}
		if cur.replaced.Load() {
			if fresh, err := ps.followReplacement(cur); fresh != nil || err != nil {
				if err != nil {
					return err
				}
				exitCh = fresh.exitedChan()
				ptyExited = false
				releaseTerminal()
				return nil
			}
		}
		if !needsSnapshot() {
			if sub, ok := cur.subscribeAt(ps.subID, ps.pos, false); ok {
				ps.setSub(sub)
				releaseTerminal()
				return ps.writeCell()
			}
		}
		_ = cur.flushVT(ps.d.ctx)
		if verr := ps.snapshotSubscribe(); verr != nil {
			if verr.Code == ErrVerbBusy {
				return &paneExit{reason: "busy: " + verr.Message}
			}
			if verr.Code == ErrVerbUnknownPane && cur.IsExited() && !cur.closedLive.Load() {
				return finishHidden()
			}
			return ps.exitReason()
		}
		releaseTerminal()
		return ps.writeSnap()
	}

	for {
		if ps.hidden.Load() {
			if err := pauseHidden(); err != nil {
				return err
			}
			if ps.sub == nil {
				return nil
			}
		}
		if !trimArmed && ps.sub.out.Oversized() {
			trim.Reset(queueTrimAfter)
			trimArmed = true
		}
		var leaseC <-chan time.Time
		if leaseArmed {
			leaseC = leaseTimer.C
		}
		var exitTC <-chan time.Time
		if exitArmed {
			exitTC = exitTimer.C
		}
		var trimC <-chan time.Time
		if trimArmed {
			trimC = trim.C
		}
		select {
		case <-gone:
			return nil
		case <-ps.cs.done:
			return nil
		case <-ps.d.ctx.Done():
			return &paneExit{reason: "the daemon stopped"}
		case <-ps.shownWake:
			continue
		case <-rightsCh:
			_, rightsCh = ps.d.manager.rights.watch()
			lastRecheck = time.Now()
			if verr := ps.recheck(); verr != nil {
				if err := flush(); err != nil {
					return err
				}
				return &paneExit{reason: "refused: " + verr.Message}
			}
		case <-ps.leaseWake:
			armLease()
		case <-leaseC:
			leaseArmed = false
			ps.expireLease()
			armLease()
		case <-trimC:
			trimArmed = false
			ps.sub.out.Trim()
		case <-exitCh:
			exitCh = nil
			ptyExited = true
			armExit()
		case <-exitTC:
			exitArmed = false
			if cur := ps.currentPTY(); cur.IsExited() {
				if ps.sub.out.Len() == 0 {
					if err := flush(); err != nil {
						return err
					}
					if fresh, err := ps.followReplacement(cur); fresh != nil || err != nil {
						if err != nil {
							return err
						}
						exitCh = fresh.exitedChan()
						ptyExited = false
						continue
					}
					return ps.exitReason()
				}
				armExit()
			}
		case <-ps.sub.out.Wake():
			if scoped && time.Since(lastRecheck) >= accessRecheckAfter {
				lastRecheck = time.Now()
				if verr := ps.recheck(); verr != nil {
					if err := flush(); err != nil {
						return err
					}
					return &paneExit{reason: "refused: " + verr.Message}
				}
			}
			replaced := false
			for {
				c, ok, closed := ps.sub.out.Pop()
				if closed {
					if err := flush(); err != nil {
						return err
					}
					if fresh, err := ps.followReplacement(ps.currentPTY()); fresh != nil || err != nil {
						if err != nil {
							return err
						}
						exitCh = fresh.exitedChan()
						ptyExited = false
						if exitArmed {
							if !exitTimer.Stop() {
								select {
								case <-exitTimer.C:
								default:
								}
							}
							exitArmed = false
						}
						replaced = true
						break
					}
					return ps.exitReason()
				}
				if !ok {
					break
				}
				if ptyExited {
					armExit()
				}
				if err := take(c); err != nil {
					return err
				}
			}
			if replaced {
				continue
			}
			if ps.images {
				if err := ps.writeCell(); err != nil {
					return err
				}
			}
			if wait := outputBatch - time.Since(sent); len(out) > 0 && wait > 0 {
				if !held {
					held = true
					batch.Reset(wait)
				}
				continue
			}
			if err := flush(); err != nil {
				return err
			}
		case <-batch.C:
			held = false
			if err := flush(); err != nil {
				return err
			}
		}
		if ps.sub.gapped.Load() && ps.sub.out.Len() == 0 {
			if err := flush(); err != nil {
				return err
			}
			if err := ps.recoverGap(); err != nil {
				return err
			}
		}
	}
}

func (ps *paneStream) recheck() *verbError {
	ps.admitMu.Lock()
	defer ps.admitMu.Unlock()
	params, _ := jsonx.Marshal(map[string]string{"session": ps.home().Name(), "window": ps.window})
	_, _, verr := ps.d.admitVerb(ps.cs, "stream-pane", params)
	return verr
}

func (ps *paneStream) recoverGap() error {
	pty := ps.currentPTY()
	pty.unsubscribeSub(ps.subID, ps.sub)
	if sub, ok := pty.subscribeAt(ps.subID, ps.pos, false); ok {
		ps.setSub(sub)
		return nil
	}
	if verr := ps.snapshotSubscribe(); verr != nil {
		if verr.Code == ErrVerbBusy {
			return &paneExit{reason: "busy: " + verr.Message}
		}
		return ps.exitReason()
	}
	return ps.writeSnap()
}

func (ps *paneStream) resnap() error {
	ps.currentPTY().unsubscribeSub(ps.subID, ps.sub)
	if verr := ps.snapshotSubscribe(); verr != nil {
		if verr.Code == ErrVerbBusy {
			return &paneExit{reason: "busy: " + verr.Message}
		}
		return ps.exitReason()
	}
	return ps.writeSnap()
}

func (ps *paneStream) writeSnap() error {
	st := ps.snap
	defer ps.dropSnap()
	if ps.snapIDs && ps.rowIDs {
		if err := ps.writeHistoryID(); err != nil {
			return err
		}
	}
	body := append(SnapshotVT(st), ps.currentPTY().cursorColor()...)
	payload := make([]byte, 12, 12+len(body))
	binary.BigEndian.PutUint64(payload[0:8], uint64(st.Seq))
	binary.BigEndian.PutUint16(payload[8:10], uint16(st.Width))
	binary.BigEndian.PutUint16(payload[10:12], uint16(st.Height))
	payload = append(payload, body...)
	if err := ps.writeFrame(paneFrameSnap, payload); err != nil {
		return err
	}
	return ps.writeGraphics()
}

func (p *PTY) cursorColor() string {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	t, ok := p.terminal.(interface{ GuestCursorColor() color.Color })
	if !ok || t.GuestCursorColor() == nil {
		return ""
	}
	r, g, b, _ := t.GuestCursorColor().RGBA()
	return fmt.Sprintf("\x1b]12;#%02x%02x%02x\x1b\\", r>>8, g>>8, b>>8)
}

func (ps *paneStream) dropSnap() {
	ps.snap, ps.gfx = nil, paneGraphics{}
	if ps.snapRelease != nil {
		ps.snapRelease()
		ps.snapRelease = nil
	}
}

func (ps *paneStream) writeResize() error {
	var payload [12]byte
	binary.BigEndian.PutUint64(payload[0:8], uint64(ps.pos))
	binary.BigEndian.PutUint16(payload[8:10], uint16(ps.cols))
	binary.BigEndian.PutUint16(payload[10:12], uint16(ps.rows))
	return ps.writeFrame(paneFrameResize, payload[:])
}

func (ps *paneStream) writeSeqFrame(typ byte, seq int64, data []byte) error {
	for len(data) > 2*maxPaneOutputFrame {
		if err := ps.writeSeqPart(typ, ps.sentTo, data[:maxPaneOutputFrame]); err != nil {
			return err
		}
		data = data[maxPaneOutputFrame:]
	}
	ps.sentTo = seq
	return ps.writeSeqPart(typ, seq, data)
}

func (ps *paneStream) writeSeqPart(typ byte, seq int64, data []byte) error {
	var head [paneFrameHeader + 8]byte
	head[0] = typ
	binary.BigEndian.PutUint32(head[1:5], uint32(8+len(data)))
	binary.BigEndian.PutUint64(head[5:13], uint64(seq))
	return ps.write(head[:], data)
}

func (ps *paneStream) writeFrame(typ byte, payload []byte) error {
	var head [paneFrameHeader]byte
	head[0] = typ
	binary.BigEndian.PutUint32(head[1:5], uint32(len(payload)))
	return ps.write(head[:], payload)
}

func (ps *paneStream) write(parts ...[]byte) error {
	cs := ps.cs
	cs.sendMu.Lock()
	defer cs.sendMu.Unlock()
	_ = cs.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		if _, err := cs.conn.Write(p); err != nil {
			cs.drop()
			return errPaneStreamGone
		}
	}
	return nil
}

func (ps *paneStream) writeError(verr *verbError) {
	body, _ := jsonx.Marshal(map[string]string{"code": verr.Code, "message": verr.Message})
	_ = ps.writeFrame(paneFrameError, body)
}

func (ps *paneStream) readClient(br *bufio.Reader) {
	var head [paneFrameHeader]byte
	for {
		if _, err := io.ReadFull(br, head[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint32(head[1:5])
		if n > maxPaneInputFrame {
			ps.writeError(newVerbError(ErrVerbInvalidRequest, fmt.Sprintf("a frame of %d bytes is larger than the limit of %d bytes. The stream ends. Send a longer paste as more than one I frame", n, maxPaneInputFrame)))
			_ = ps.cs.conn.Close()
			return
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(br, payload); err != nil {
			return
		}
		switch head[0] {
		case paneFrameInput, paneFrameInputAt:
			at, data, ok := inputFrame(head[0], payload)
			if !ok {
				ps.writeError(newVerbError(ErrVerbInvalidRequest, "a J frame starts with its 8-byte stream offset. This one is shorter, so the daemon skipped it"))
				continue
			}
			if verr := ps.queueInput(at, data); verr != nil {
				ps.writeError(verr)
			} else if len(data) > 0 {
				ps.wakeFromHidden()
				ps.noteActivity()
			}
		case paneFrameLease:
			if verr := ps.lease(payload); verr != nil {
				ps.writeError(verr)
			}
		case paneFrameViewer:
			if verr := ps.report(payload); verr != nil {
				ps.writeError(verr)
			}
		case paneFrameShown:
			if verr := ps.show(payload); verr != nil {
				ps.writeError(verr)
			}
		case paneFrameActivity:
			ps.wakeFromHidden()
			ps.noteActivity()
		default:
			ps.writeError(newVerbError(ErrVerbInvalidRequest, fmt.Sprintf("frame type 0x%02x is not one a client sends. The daemon skipped it", head[0])))
		}
	}
}

func (ps *paneStream) queueInput(at int64, data []byte) *verbError {
	if len(data) == 0 {
		return nil
	}
	if verr := ps.admitInput(); verr != nil {
		LogBasic("Stream of pane %s refused an input frame: %s", shortWindowID(ps.window), verr.Message)
		return verr
	}
	accepted, waiting, first, ok := ps.in.push(at, data)
	if ok {
		return nil
	}
	if first {
		LogBasic("Stream of pane %s refuses input: the pane has not read %d bytes. The client is told to send again from byte %d", shortWindowID(ps.window), waiting, accepted)
	}
	msg := fmt.Sprintf("the pane has not read the last %d bytes of input. This frame and every frame after it until the pane reads were not typed. Send again from byte %d of this stream's input", waiting, accepted)
	if at >= 0 && at != accepted {
		msg = fmt.Sprintf("this frame starts at byte %d, and the stream has taken %d bytes. It was not typed. Send again from byte %d", at, accepted, accepted)
	}
	body, _ := jsonx.Marshal(map[string]any{"code": ErrVerbBusy, "accepted": accepted, "message": msg})
	_ = ps.writeFrame(paneFrameError, body)
	return nil
}

func inputFrame(kind byte, payload []byte) (at int64, data []byte, ok bool) {
	if kind == paneFrameInput {
		return -1, payload, true
	}
	if len(payload) < 8 {
		return 0, nil, false
	}
	off := binary.BigEndian.Uint64(payload)
	if off > 1<<62 {
		return 0, nil, false
	}
	return int64(off), payload[8:], true
}

type paneInput struct {
	mu       sync.Mutex
	wake     chan struct{}
	frames   [][]byte
	bytes    int
	accepted int64
	refusing bool
	closed   bool
}

func (q *paneInput) push(at int64, data []byte) (accepted int64, waiting int, first, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return q.accepted, q.bytes, false, false
	}
	if at >= 0 && at != q.accepted {
		return q.accepted, q.bytes, false, false
	}
	if q.refusing || len(q.frames) > 0 && (q.bytes+len(data) > paneInputBytes || len(q.frames) >= paneInputFrames) {
		first = !q.refusing
		q.refusing = true
		return q.accepted, q.bytes, first, false
	}
	q.frames = append(q.frames, data)
	q.bytes += len(data)
	q.accepted += int64(len(data))
	if q.wake == nil {
		q.wake = make(chan struct{}, 1)
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return q.accepted, q.bytes, false, true
}

func (q *paneInput) pop() ([][]byte, chan struct{}) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.wake == nil && !q.closed {
		q.wake = make(chan struct{}, 1)
	}
	frames := q.frames
	q.frames = nil
	return frames, q.wake
}

func (q *paneInput) written(n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.bytes -= n
	if q.bytes == 0 && len(q.frames) == 0 {
		q.refusing = false
	}
}

func (q *paneInput) discard() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	for _, data := range q.frames {
		q.bytes -= len(data)
	}
	q.frames = nil
}

func (q *paneInput) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	if q.wake != nil {
		close(q.wake)
		q.wake = nil
	}
}

func (ps *paneStream) admitInput() *verbError {
	ps.admitMu.Lock()
	defer ps.admitMu.Unlock()
	home := ps.home()
	params, _ := jsonx.Marshal(map[string]string{"session": home.Name(), "window": ps.window})
	if _, _, verr := ps.d.admitVerb(ps.cs, "send-text", params); verr != nil {
		return verr
	}
	return ps.d.recheckTyping(ps.cs, "send-text", home, ps.window)
}

func (ps *paneStream) writeInput() {
	for {
		frames, wake := ps.in.pop()
		for _, data := range frames {
			pty := ps.currentPTY()
			ps.d.noteTyped(pty, data)
			asked := ps.home().paneAsks(ps.window)
			if _, err := pty.writeHuman(data, asked); err != nil {
				LogBasic("Stream of pane %s could not type %d bytes: %v", shortWindowID(ps.window), len(data), err)
				ps.writeError(ptyWriteError(err))
			} else {
				ps.cs.lastInput.Store(time.Now().UnixNano())
			}
			ps.in.written(len(data))
		}
		if wake == nil {
			return
		}
		if len(frames) == 0 {
			<-wake
		}
	}
}

func (ps *paneStream) lease(payload []byte) *verbError {
	if len(payload) != 4 && len(payload) != 8 {
		return newVerbError(ErrVerbInvalidRequest, "a lease frame is 4 bytes, cols and rows, or 8 with the cell width and height in pixels after them")
	}
	cols := int(binary.BigEndian.Uint16(payload[0:2]))
	rows := int(binary.BigEndian.Uint16(payload[2:4]))
	if len(payload) == 8 {
		ps.leaseMu.Lock()
		ps.cellW = min(int(binary.BigEndian.Uint16(payload[4:6])), maxLeaseDim)
		ps.cellH = min(int(binary.BigEndian.Uint16(payload[6:8])), maxLeaseDim)
		ps.leaseMu.Unlock()
	}
	if verr := checkLeaseSize(cols, rows); verr != nil {
		return verr
	}
	if cols > 0 {
		if verr := ps.admitLease(cols, rows); verr != nil {
			return verr
		}
	}
	if err := ps.setLease(cols, rows, false); err != nil {
		return newVerbError(ErrVerbInternal, "could not resize the pane: "+err.Error())
	}
	return nil
}

func (ps *paneStream) admitLease(cols, rows int) *verbError {
	ps.admitMu.Lock()
	defer ps.admitMu.Unlock()
	params, _ := jsonx.Marshal(map[string]any{"session": ps.home().Name(), "window": ps.window, "width": cols, "height": rows})
	_, _, verr := ps.d.admitVerb(ps.cs, "resize", params)
	return verr
}

func (ps *paneStream) setLease(cols, rows int, now bool) error {
	ps.leaseMu.Lock()
	defer ps.leaseMu.Unlock()
	if ps.closed {
		return nil
	}
	ps.leased = cols > 0
	ps.leaseCols, ps.leaseRows = cols, rows
	ps.leaseAt = time.Now().UnixNano()
	pty := ps.currentPTY()
	home := ps.followHomeLocked()
	if ps.fit {
		pty.setNoClients(home.tuiClients.Load() == 0)
		home.syncZoomed(pty)
	}
	pty.noteLeadOwner(ps.d.viewerLeadOwner(home.ID))
	l := paneLease{width: cols, height: rows,
		fit: ps.fit, yield: ps.yield, cellW: ps.cellW, cellH: ps.cellH, owner: ps.owner}
	if now {
		err := pty.setViewerLeaseNow(ps.subID, l)
		ps.signalLease()
		return err
	}
	err := pty.SetViewerLease(ps.subID, l)
	ps.signalLease()
	return err
}

func (ps *paneStream) writeFinalSnap(releaseTerminal func()) error {
	pty := ps.currentPTY()
	_ = pty.flushVT(ps.d.ctx)
	w, h := pty.Size()
	release, ok := ps.d.readBudgetFor(ps.cs).acquire(int64(paneStreamScrollback+h)*int64(w)*snapCellBytes, readBudgetWait)
	if !ok {
		return nil
	}
	rseq := pty.resizeSeq.Load()
	st, first, ids, gfx := pty.streamState(paneStreamScrollback, ps.images)
	releaseTerminal()
	if st == nil {
		release()
		return nil
	}
	pictures, room := ps.d.readBudgetFor(ps.cs).acquire(gfx.size(), readBudgetWait)
	if !room {
		release()
		return nil
	}
	ps.snap, ps.snapRelease = st, func() {
		release()
		pictures()
	}
	ps.snapFirst, ps.snapIDs, ps.gfx = first, ids, gfx
	ps.pos = st.Seq
	ps.cols, ps.rows = st.Width, st.Height
	ps.resizeSeq = rseq
	return ps.writeSnap()
}

func (ps *paneStream) signalLease() {
	if ps.leaseWake == nil {
		return
	}
	select {
	case ps.leaseWake <- struct{}{}:
	default:
	}
}

func (ps *paneStream) wakeFromHidden() {
	if !ps.hidden.Swap(false) {
		return
	}
	ps.signalShown()
}

func (ps *paneStream) signalShown() {
	if ps.shownWake == nil {
		return
	}
	select {
	case ps.shownWake <- struct{}{}:
	default:
	}
}

func (ps *paneStream) noteActivity() {
	if ps.owner == "" {
		return
	}
	ps.d.noteViewerActivity(ps.home().ID, ps.owner)
}

func (ps *paneStream) report(payload []byte) *verbError {
	var r ViewerReport
	if err := jsonx.Unmarshal(payload, &r); err != nil {
		return newVerbError(ErrVerbInvalidRequest, "a viewer frame is a JSON viewer report: "+err.Error())
	}
	ps.leaseMu.Lock()
	defer ps.leaseMu.Unlock()
	if ps.closed {
		return nil
	}
	ps.viewer, ps.viewerReport = true, r
	home := ps.home()
	if ps.viewerSess != nil && ps.viewerSess != home {
		ps.viewerSess.removeViewer(ps.subID)
	}
	ps.viewerSess = home
	home.addViewer(ps.subID, ps.window, r)
	ps.d.rexViewersChanged(r)
	return nil
}

func (ps *paneStream) show(payload []byte) *verbError {
	if len(payload) != 1 || payload[0] > 2 {
		return newVerbError(ErrVerbInvalidRequest, "a shown frame is one byte: 0 hidden, 1 on screen, 2 on screen and focused")
	}
	ps.leaseMu.Lock()
	if ps.closed {
		ps.leaseMu.Unlock()
		return nil
	}
	ps.setShownLocked(payload[0])
	ps.leaseMu.Unlock()
	ps.hidden.Store(payload[0] == 0)
	ps.signalShown()
	return nil
}

func (ps *paneStream) setShownLocked(v byte) {
	if v != 2 && ps.shownSess == nil {
		ps.shown = v
		return
	}
	home, moved := ps.updateViewerFocus(v)
	if v == 2 && ps.d.mayActAsHuman(ps.cs) {
		home.noteViewerLooked(ps.window, moved)
	}
}

func (ps *paneStream) updateViewerFocus(v byte) (*Session, bool) {
	ps.d.hostFocusMu.Lock()
	defer ps.d.hostFocusMu.Unlock()
	home := ps.home()
	moved := v == 2 && (ps.shown != 2 || ps.shownSess != home)
	if ps.shownSess != nil && ps.shownSess != home {
		ps.d.setViewerFocusLocked(ps.shownSess, ps.subID, "")
	}
	ps.shown = v
	if v != 2 {
		ps.d.setViewerFocusLocked(home, ps.subID, "")
		ps.shownSess = nil
	} else if moved {
		ps.shownSess = home
		ps.d.setViewerFocusLocked(home, ps.subID, ps.window)
	}
	return home, moved
}

func (ps *paneStream) home() *Session {
	if pty := ps.currentPTY(); pty != nil {
		if s := pty.owner(); s != nil {
			return s
		}
	}
	return ps.sess
}

func (ps *paneStream) followHomeLocked() *Session {
	home := ps.home()
	if ps.viewer && ps.viewerSess != home {
		if ps.viewerSess != nil {
			ps.viewerSess.removeViewer(ps.subID)
		}
		home.addViewer(ps.subID, ps.window, ps.viewerReport)
		ps.viewerSess = home
		ps.d.rexViewersChanged(ps.viewerReport)
	}
	return home
}

func (ps *paneStream) expireLease() {
	ps.leaseMu.Lock()
	if !ps.leased || ps.closed || ps.keep || time.Since(time.Unix(0, ps.leaseAt)) < paneLeaseTTL {
		ps.leaseMu.Unlock()
		return
	}
	ps.leased = false
	err := ps.currentPTY().SetLease(ps.subID, 0, 0)
	ps.leaseMu.Unlock()
	if err != nil {
		LogBasic("Pane %s: an expired lease could not resize the pane: %v", shortWindowID(ps.window), err)
	}
	LogBasic("Client %s let its lease on pane %s expire", ps.cs.clientID, shortWindowID(ps.window))
	ps.writeError(newVerbError(ErrVerbLeaseExpired, fmt.Sprintf("the lease was not renewed for %s and was released. Send an L frame to hold the pane again", paneLeaseTTL)))
}

func (p *PTY) subscribeAt(clientID string, fromSeq int64, fromSnapshot bool) (*ptySubscriber, bool) {
	p.subscribersMu.Lock()
	defer p.subscribersMu.Unlock()
	if p.ctx.Err() != nil {
		return nil, false
	}
	if _, ok := p.subscribers[clientID]; ok {
		return nil, false
	}
	p.outputMu.RLock()
	ahead := fromSeq > p.outputSeq
	p.outputMu.RUnlock()
	if ahead {
		return nil, false
	}
	p.subscribeLocked(clientID, fromSeq, fromSnapshot)
	sub := p.subscribers[clientID]
	if sub.missed {
		sub.out.Close()
		delete(p.subscribers, clientID)
		p.subscriberCount.Store(int32(len(p.subscribers)))
		return nil, false
	}
	return sub, true
}

func (p *PTY) sizeAt(seq int64) (int, int) {
	p.outputMu.RLock()
	defer p.outputMu.RUnlock()
	for _i := len(p.resizeMarks) - 1; _i >= 0; _i-- {
		m := p.resizeMarks[_i]
		if m.Seq <= seq {
			return m.Width, m.Height
		}
	}
	return p.spawnW, p.spawnH
}
