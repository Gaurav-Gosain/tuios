package session

import (
	"bufio"
	"context"
	"errors"
	"net"
	"path/filepath"
	"time"
)

// Copier runs copies in an app that has no daemon of its own, such as the
// phone app, with the code that runs transfer-start in the daemon. One end of
// a copy is a path in the app's own files (Host empty) or a machine that Dial
// reaches, and so is the other. A copy pauses, goes on after a lost link and
// after a restart of the app, and is checked with sha256, as in the daemon.
//
// Its fields are functions and never name Daemon. A type that an app keeps in
// an interface makes the linker keep the exported methods of every type it
// names, and those of Daemon are the whole daemon.
type Copier struct {
	cancel  context.CancelFunc
	start   func(src, dst Endpoint, o CopyOptions) (TransferRow, error)
	rows    func() []TransferRow
	control func(op, id string) error
	answer  func(id, choice string) error
	clear   func(id string)
}

// CopierOptions say where a Copier keeps its journal and how it reaches a
// machine.
type CopierOptions struct {
	// Dir holds the journal of the copies.
	Dir string
	// Dial opens a new connection to the daemon on host for file bytes, or
	// for a short call when bulk is false. An error makes the copy wait and
	// try again.
	Dial func(ctx context.Context, host string, bulk bool) (net.Conn, error)
	// Keep is how long a copy that ended stays in the list, 30 minutes when
	// zero.
	Keep time.Duration
	// Changed runs after a copy changes its state, and at most four times a
	// second for each copy while it moves bytes. It must not block.
	Changed func(row TransferRow)
}

// CopyOptions are how Start copies.
type CopyOptions struct {
	// Move removes the original once the copy is checked.
	Move bool
	// Conflict is what to do with a file that is there and differs: replace,
	// keep-both, merge, skip, ask or fail, which is also the empty string.
	Conflict string
	// Place is into for a destination that is a folder, auto to read it as cp
	// does, or empty for the full path of the copy.
	Place string
	// Label is what keep-both puts in the name of the copy, such as "from tablet".
	Label string
}

var errNoCopy = errors.New("this copy is not in the list any more")

// NewCopier starts a Copier, which goes on with the copies in its journal.
func NewCopier(o CopierOptions) *Copier {
	ctx, cancel := context.WithCancel(context.Background())
	d := &Daemon{ctx: ctx, cancel: cancel}
	d.dialFiles = func(ctx context.Context, host string, bulk bool) (*hostFiles, error) {
		conn, err := o.Dial(ctx, host, bulk)
		if err != nil {
			return nil, &VerbCallError{Code: ErrVerbHostUnreachable, Message: err.Error()}
		}
		return &hostFiles{rw: conn, br: bufio.NewReaderSize(conn, 256<<10)}, nil
	}
	d.transfers = newTransferManager(d, positiveOr(o.Keep, transferKeepDone))
	d.transfers.dir = o.Dir
	d.transfers.parts.path = filepath.Join(o.Dir, transferPartDirsFile)
	d.transfers.changed = o.Changed
	d.transfers.load()
	m := d.transfers
	return &Copier{cancel: cancel, start: m.startCopy, rows: m.rows, control: m.controlCopy, answer: m.answerCopy, clear: m.clearCopies}
}

// Close stops every copy where it is. A new Copier with the same Dir goes on
// with them.
func (c *Copier) Close() { c.cancel() }

// Start copies src to dst.
func (c *Copier) Start(src, dst Endpoint, o CopyOptions) (TransferRow, error) {
	if verr := checkKeepLabel(o.Label); verr != nil {
		return TransferRow{}, callError(verr)
	}
	for _, e := range []*Endpoint{&src, &dst} {
		if e.Host == "" && !filepath.IsAbs(e.Path) || e.Host != "" && e.Path != "" && !IsHostPath(e.Path) {
			return TransferRow{}, callError(invalidParam("path", "give an absolute path: "+echoName(e.Path)))
		}
	}
	if dst.Path == "" {
		o.Place = "into"
	}
	return c.start(src, dst, o)
}

func (m *transferManager) startCopy(src, dst Endpoint, o CopyOptions) (TransferRow, error) {
	j, err := m.start(src, dst, transferOptions{Move: o.Move, Conflict: o.Conflict, Place: o.Place, Label: o.Label, NoPerms: true})
	if err != nil {
		return TransferRow{}, callError(busyTransferError(err))
	}
	return j.row(), nil
}

// Copies lists the copies, newest first.
func (c *Copier) Copies() []TransferRow { return c.rows() }

func (m *transferManager) controlCopy(op, id string) error {
	j := m.get(id)
	if j == nil {
		return errNoCopy
	}
	m.control(j, op)
	return nil
}

// Pause stops a copy and keeps what it copied.
func (c *Copier) Pause(id string) error { return c.control("pause", id) }

// Resume goes on with a paused copy, tries a waiting one now, or tries a
// failed one again from where it stopped.
func (c *Copier) Resume(id string) error { return c.control("resume", id) }

// Cancel stops a copy and removes the unfinished file.
func (c *Copier) Cancel(id string) error { return c.control("cancel", id) }

// Answer says what to do with every file of a copy in state conflict:
// replace, keep-both or skip.
func (c *Copier) Answer(id, choice string) error { return c.answer(id, choice) }

func (m *transferManager) answerCopy(id, choice string) error {
	j := m.get(id)
	if j == nil {
		return errNoCopy
	}
	j.answer(nil, choice, true)
	return nil
}

// Clear removes a copy that ended from the list, or with an empty id every
// one that ended.
func (c *Copier) Clear(id string) { c.clear(id) }

func (m *transferManager) clearCopies(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropLocked(func(j *transferJob) bool { return transferEnded(j.state) && (id == "" || id == j.id) })
}
