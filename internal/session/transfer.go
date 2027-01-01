package session

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

const transferMaxRunning = 3

const transferKeepDone = 30 * time.Minute

const transferTailCheck = 1 << 20

const transferHashTimeout = 30 * time.Minute

const transferConflictsShown = 200

// ErrVerbSourceChanged is a file that changed on its machine while it was
// copied: its size or modification time is not what the copy started from.
const ErrVerbSourceChanged = "source_changed"

// Endpoint is one end of a copy: a path on this machine (Host empty) or on a
// configured host.
type Endpoint struct {
	Host string `json:"host,omitempty"`
	Path string `json:"path"`
}

func (e Endpoint) String() string {
	if e.Host == "" {
		return e.Path
	}
	return e.Host + ":" + e.Path
}

const (
	transferQueued    = "queued"
	transferRunning   = "running"
	transferVerifying = "verifying"
	transferWaiting   = "waiting"
	transferPaused    = "paused"
	transferConflict  = "conflict"
	transferDone      = "done"
	transferFailed    = "failed"
	transferCancelled = "cancelled"
)

type transferOptions struct {
	Human             bool
	Move              bool
	Conflict          string
	Each              string
	Place             string
	Mkdir             bool
	Label             string
	Private           bool
	NoPerms           bool
	NoTimes           bool
	NoCompress        bool
	RateLimit         int64
	Pane, PaneSession string
	PaneRoot          string
	Link              *transferLink
	Hold              string
	SrcHold           string
}

type transferJob struct {
	id       string
	src, dst Endpoint
	opts     transferOptions
	created  time.Time

	done  atomic.Int64
	wire  atomic.Int64
	acked atomic.Int64

	mu               sync.Mutex
	state            string
	size             int64
	isDir            bool
	files            int
	filesDone        int
	finished         map[string]bool
	target           string
	namedTarget      string
	resolvedSource   string
	pinDir           string
	partMu           sync.Mutex
	partTarget       string
	current          string
	curBase          int64
	curSize          int64
	final            string
	hash             string
	verified         bool
	errText          string
	errCode          string
	resumedAt        int64
	resumes          int
	restarts         int
	started          time.Time
	ended            time.Time
	samples          []rateSample
	skipped          []SkippedItem
	skippedCount     int
	denied           int
	same             int
	conflictsSkipped int
	conflictsLeft    int
	failedFiles      int
	pending          []ConflictItem
	protectedAnswer  string
	answers          map[string]string
	answerAll        string
	answered         chan struct{}
	emitted          string
	lastProgress     time.Time
	saved            time.Time
	saveMu           sync.Mutex
	small            bool
	cancel           context.CancelFunc
	stop             transferStop
	wake             chan struct{}
	retryAt          time.Time
	limiter          rateLimiter
	ranges           map[string][]*byteRange
	noRanges         bool
	relay            *TransferRelay
	relayAsked       time.Time
}

type transferLink struct {
	Peer  string `json:"peer,omitempty"`
	Keyed bool   `json:"keyed,omitempty"`
}

func (j *transferJob) gate() *connState {
	if j.opts.Link == nil {
		return nil
	}
	return &connState{viaLink: true, linkHuman: j.opts.Human, linkPeer: j.opts.Link.Peer, linkKeyed: j.opts.Link.Keyed, clientID: "transfer " + j.id}
}

func (m *transferManager) linkAllowed(j *transferJob) error {
	if j.opts.Link == nil {
		return nil
	}
	if verr := m.d.checkLinkCaps(j.gate(), "transfer-start", []string{capRelay, config.LinkAllowFiles}); verr != nil {
		return permanent(verr.Code, verr.Message)
	}
	return nil
}

func (m *transferManager) failRevoked() {
	m.mu.Lock()
	jobs := make([]*transferJob, 0, len(m.order))
	for _, id := range m.order {
		jobs = append(jobs, m.jobs[id])
	}
	m.mu.Unlock()
	for _, j := range jobs {
		if j.opts.Link == nil || transferEnded(j.getState()) {
			continue
		}
		err := m.linkAllowed(j)
		if err == nil {
			continue
		}
		var te *transferError
		_ = errors.As(err, &te)
		var cancel context.CancelFunc
		revoked := false
		j.set(func(j *transferJob) {
			if revoked = j.to(transferFailed); !revoked {
				return
			}
			j.errText, j.errCode = te.msg, te.code
			j.ended = time.Now()
			if j.cancel != nil {
				j.stop = transferStopRevoke
				cancel = j.cancel
			}
		})
		if !revoked {
			continue
		}
		LogBasic("Transfer %s stops: the link policy no longer lets %q copy here", j.id, j.opts.Link.Peer)
		if cancel != nil {
			cancel()
			continue
		}
		m.abortParts(j)
		m.note(j, false)
		select {
		case j.wake <- struct{}{}:
		default:
		}
	}
}

func (m *transferManager) end(j *transferJob, host string) fileEnd {
	e := fileEnd{d: m.d, host: host, human: j.opts.Human, wire: &j.wire, ack: j.ack, hold: j.opts.Hold}
	if host != j.dst.Host {
		e.hold = j.opts.SrcHold
	}
	if host == "" {
		e.gate = j.gate()
		e.acc = access{cs: e.gate, pane: j.opts.PaneRoot}
	}
	return e
}

type rateSample struct {
	at    time.Time
	acked int64
}

// ConflictItem is a file a copy found at its destination with other bytes.
type ConflictItem struct {
	Protected bool   `json:"protected,omitempty"`
	Existing  bool   `json:"existing,omitempty"`
	Rel       string `json:"rel"`
	Path      string `json:"path"`
	SrcSize   int64  `json:"src_size"`
	SrcMTime  int64  `json:"src_mtime,omitempty"`
	DstSize   int64  `json:"dst_size"`
	DstMTime  int64  `json:"dst_mtime,omitempty"`
}

type transferManager struct {
	d       *Daemon
	keep    time.Duration
	parts   *partDirs
	sums    partSums
	mu      sync.Mutex
	jobs    map[string]*transferJob
	order   []string
	running chan struct{}
	small   chan struct{}
	writes  writeGate
	folders sync.Map
	dir     string
	changed func(TransferRow)
}

func newTransferManager(d *Daemon, keep time.Duration) *transferManager {
	return &transferManager{d: d, keep: keep, parts: newPartDirs(), jobs: map[string]*transferJob{},
		running: make(chan struct{}, transferMaxRunning), small: make(chan struct{}, transferMaxSmall),
	}
}

func newTransferID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

var errTransferBusy = errors.New("busy")

func newJob(id string, src, dst Endpoint, o transferOptions) *transferJob {
	return &transferJob{
		id:       id,
		src:      src,
		dst:      dst,
		opts:     o,
		created:  time.Now(),
		state:    transferQueued,
		finished: map[string]bool{},
		answers:  map[string]string{},
		answered: make(chan struct{}, 1),
		wake:     make(chan struct{}, 1),
	}
}

func busyKey(host, path string) string {
	if host == "" && path != "" {
		return realParent(filepath.Clean(path))
	}
	return path
}

func (j *transferJob) nests() bool { return j.opts.Place == "auto" || j.opts.Place == "into" }

func (j *transferJob) clashes(other *transferJob) bool {
	if j.dst.Path == "" || j.dst.Host != other.dst.Host {
		return false
	}
	key, name := busyKey(j.dst.Host, j.dst.Path), transferName(j.src.Path)
	if target := other.busyTarget(); target != "" {
		target = busyKey(other.dst.Host, target)
		return target == key || j.nests() && target == busyKey(j.dst.Host, joinRemote(j.dst.Path, name))
	}
	if other.dst.Path == "" || busyKey(other.dst.Host, other.dst.Path) != key {
		return false
	}
	return !j.nests() || !other.nests() || name == transferName(other.src.Path)
}

func (m *transferManager) start(src, dst Endpoint, o transferOptions) (*transferJob, error) {
	j := newJob(newTransferID(), src, dst, o)
	m.mu.Lock()
	for _, id := range m.order {
		other := m.jobs[id]
		if !transferEnded(other.getState()) && j.clashes(other) {
			m.mu.Unlock()
			return nil, errfmt.Errorf("%w: copy %s writes %s", errTransferBusy, other.id, dst)
		}
	}
	m.jobs[j.id] = j
	m.order = append(m.order, j.id)
	m.pruneLocked()
	m.mu.Unlock()
	from := "the person"
	if o.Pane != "" {
		from = "pane " + shortWindowID(o.Pane)
	}
	LogBasic("Transfer %s starts for %s: %s to %s (move %v, conflict %q, each %q)", j.id, from, src, dst, o.Move, o.Conflict, o.Each)
	m.note(j, true)
	go m.run(j)
	return j, nil
}

type transferStop string

const (
	transferStopNone   transferStop = ""
	transferStopPause  transferStop = "pause"
	transferStopCancel transferStop = "cancel"
	transferStopRevoke transferStop = "revoke"
)

func (j *transferJob) to(state string) bool {
	if transferEnded(j.state) {
		return false
	}
	j.state = state
	return true
}

func (j *transferJob) reopen() {
	if j.state == transferFailed {
		j.state = transferQueued
	}
}

func transferTestHold(id string) {
	if d := testknob.Millis("transfer_hold_ms"); d > 0 {
		LogBasic("Transfer %s holds before its verify", id)
		time.Sleep(min(d, time.Minute))
	}
}

//go:noinline
func transferEnded(state string) bool {
	return state == transferDone || state == transferFailed || state == transferCancelled
}

func (m *transferManager) get(id string) *transferJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.jobs[id]
}

func (m *transferManager) pruneLocked() {
	keep := m.keep
	m.dropLocked(func(j *transferJob) bool {
		return !j.ended.IsZero() && time.Since(j.ended) >= keep
	})
}

func (m *transferManager) dropLocked(gone func(j *transferJob) bool) int {
	keep := m.order[:0]
	n := 0
	for _, id := range m.order {
		j := m.jobs[id]
		j.mu.Lock()
		drop := gone(j)
		failed := j.state == transferFailed
		j.mu.Unlock()
		if drop {
			delete(m.jobs, id)
			m.forget(j)
			if failed {
				go m.abortParts(j)
			}
			m.publish(EventTransfer, transferRemoved, j)
			n++
			continue
		}
		keep = append(keep, id)
	}
	m.order = keep
	return n
}

func (j *transferJob) set(f func(j *transferJob)) {
	j.mu.Lock()
	f(j)
	j.mu.Unlock()
}

func (j *transferJob) getState() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state
}

func (j *transferJob) getTarget() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.target
}

func (m *transferManager) run(j *transferJob) {
	ctx := m.d.ctx
	backoff := []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 5 * time.Second}
	tries := 0
	for {
		if st := j.getState(); st == transferPaused {
			select {
			case <-j.wake:
				continue
			case <-ctx.Done():
				return
			}
		} else if st == transferCancelled || st == transferFailed {
			return
		}

		select {
		case m.small <- struct{}{}:
		case <-ctx.Done():
			return
		}
		slot := func() { <-m.small }
		actx, cancel := context.WithCancel(ctx)
		held := false
		j.set(func(j *transferJob) {
			if j.state == transferPaused || j.state == transferCancelled || j.state == transferFailed {
				held = true
				return
			}
			j.cancel = cancel
			if j.started.IsZero() {
				j.started = time.Now()
			}
			j.limiter = rateLimiter{rate: j.opts.RateLimit}
		})
		if held {
			cancel()
			slot()
			continue
		}
		err := m.attempt(actx, j, &slot)
		cancel()
		slot()

		j.mu.Lock()
		stop := j.stop
		j.stop = transferStopNone
		j.cancel = nil
		j.mu.Unlock()

		switch {
		case stop == transferStopRevoke:
			m.abortParts(j)
			m.note(j, false)
			return
		case err == nil:
			m.abortParts(j)
			j.set(func(j *transferJob) {
				if j.to(transferDone) {
					j.ended = time.Now()
				}
				j.current = ""
			})
			LogBasic("Transfer %s finished: %s to %s, %d bytes, %d over the links", j.id, j.src, j.dst, j.done.Load(), j.wire.Load())
			m.note(j, false)
			return
		case stop == transferStopCancel:
			m.abortParts(j)
			j.set(func(j *transferJob) {
				if j.to(transferCancelled) {
					j.ended = time.Now()
				}
			})
			LogBasic("Transfer %s cancelled: %s to %s", j.id, j.src, j.dst)
			m.note(j, false)
			return
		case stop == transferStopPause:
			j.set(func(j *transferJob) { j.to(transferPaused) })
			m.note(j, false)
			tries = 0
			continue
		case ctx.Err() != nil:
			return
		}

		var te *transferError
		if errors.As(err, &te) && !te.retry {
			if te.code == ErrVerbHashMismatch && j.restarts == 0 {
				j.set(func(j *transferJob) { j.restarts++ })
				continue
			}
			m.abortParts(j)
			j.set(func(j *transferJob) {
				if !j.to(transferFailed) {
					return
				}
				j.errText, j.errCode = te.msg, te.code
				if te.code == ErrVerbHashMismatch {
					j.errText = "The copy did not match the original twice. The disk or the file may be changing. " + te.msg
				}
				j.ended = time.Now()
			})
			LogBasic("Transfer %s failed: %s", j.id, te.msg)
			m.note(j, false)
			return
		}
		wait := backoff[min(tries, len(backoff)-1)]
		tries++
		host := j.src.Host
		if host == "" {
			host = j.dst.Host
		}
		msg := err.Error()
		if host != "" {
			msg = host + " went away. The copy goes on when it is back."
		}
		j.set(func(j *transferJob) {
			if !j.to(transferWaiting) {
				return
			}
			j.errText, j.errCode = msg, ErrVerbHostUnreachable
			j.retryAt = time.Now().Add(wait)
		})
		LogBasic("Transfer %s waits %v: %v", j.id, wait, err)
		m.note(j, false)
		select {
		case <-time.After(wait):
		case <-j.wake:
		case <-ctx.Done():
			return
		}
	}
}

type transferError struct {
	code  string
	msg   string
	retry bool
}

func (e *transferError) Error() string { return e.msg }

//go:noinline
func permanent(code, msg string) error { return &transferError{code: code, msg: msg} }

func classify(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*transferError](err); ok {
		return err
	}
	if ve, ok := errors.AsType[*VerbCallError](err); ok {
		switch ve.Code {
		case ErrVerbHostUnreachable, ErrVerbHostRefused, ErrVerbBusy, ErrVerbTooManyConnections:
			return &transferError{code: ve.Code, msg: ve.Message, retry: true}
		}
		return &transferError{code: ve.Code, msg: ve.Message}
	}
	if _, ok := errors.AsType[*federation.LinkRefusal](err); ok {
		return permanent(ErrVerbForbidden, err.Error())
	}
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		v := fileError("copy", pe.Path, err)
		return &transferError{code: v.Code, msg: v.Message}
	}
	return &transferError{code: ErrVerbHostUnreachable, msg: err.Error(), retry: true}
}

func (m *transferManager) attempt(ctx context.Context, j *transferJob, slot *func()) error {
	if err := m.linkAllowed(j); err != nil {
		return err
	}
	src := m.end(j, j.src.Host)
	dst := m.end(j, j.dst.Host)

	info, err := src.namedSource(ctx, j)
	if err != nil {
		return classify(err)
	}
	if !info.exists {
		return permanent(ErrVerbNoFile, j.src.String()+" does not exist")
	}
	if err := m.takeTurn(ctx, j, info, slot); err != nil {
		return err
	}
	target, err := m.resolveTarget(ctx, j, dst, info)
	if err != nil {
		return classify(err)
	}
	if j.pinDir != "" {
		release, err := dst.holdFolder(ctx, j)
		if err != nil {
			return classify(err)
		}
		defer release()
	}
	if err := m.checkMoveHolds(ctx, j, src, dst, target); err != nil {
		return err
	}
	if j.opts.Private || j.opts.NoPerms {
		info.perm = 0
	}
	if j.opts.NoTimes {
		info.mtime = 0
	}
	if info.links && !src.local() {
		src.copyRoot = src.source
		if !info.isDir {
			src.copyRoot = path.Dir(src.source)
		}
	}
	if info.link != nil {
		return m.attemptLink(ctx, j, dst, info, target)
	}
	if !info.isDir {
		return m.attemptFile(ctx, j, src, dst, info, target)
	}
	return m.attemptDir(ctx, j, src, dst, info, target)
}

func (m *transferManager) resolveTarget(ctx context.Context, j *transferJob, dst fileEnd, info statResult) (string, error) {
	if t := j.getTarget(); t != "" {
		return t, nil
	}
	target := j.dst.Path
	if target == "" {
		dir, err := dst.receiveDir(ctx)
		if err != nil {
			return "", err
		}
		target = dir
	}
	place := j.opts.Place
	if place == "contents" && !info.isDir {
		place = "auto"
	}
	named := target
	st, err := dst.namedStat(ctx, target, j)
	if err != nil {
		return "", err
	}
	if st.resolved != "" {
		target = st.resolved
	}
	if st.resolved != "" || st.isDir && st.links {
		j.pinDir = dst.folderOf(target, st.isDir)
	}
	if place == "auto" || place == "into" {
		switch {
		case st.exists && st.isDir || !st.exists && place == "into" && j.opts.Mkdir:
			target = joinRemote(target, transferName(j.src.Path))
			named = joinRemote(named, transferName(j.src.Path))
		case place == "into" && st.receive:
			if err := dst.mkdir(ctx, target); err != nil {
				return "", err
			}
			target = joinRemote(target, transferName(j.src.Path))
			named = joinRemote(named, transferName(j.src.Path))
		case place == "into" && !st.exists:
			return "", permanent(ErrVerbNoFile, missingCopyFolder(j.dst.String()))
		case place == "into":
			return "", permanent(ErrVerbInvalidParams, echoName(j.dst.String())+" is not a folder. Choose a folder for the copy.")
		}
	}
	if j.src.Host == j.dst.Host {
		from := cmp.Or(j.resolvedSource, j.src.Path)
		s, t := filepath.Clean(from), filepath.Clean(target)
		if s == t {
			return "", permanent(ErrVerbInvalidParams, "Both paths name one file. Choose another destination.")
		}
		if info.isDir && pathUnder(t, s) {
			return "", permanent(ErrVerbInvalidParams, "a folder cannot be copied into itself: "+j.dst.String())
		}
		rel, _, err := dst.relation(ctx, from, target)
		if err != nil {
			return "", err
		}
		switch {
		case rel == relSame:
			return "", permanent(ErrVerbInvalidParams, j.src.String()+" and "+Endpoint{Host: j.dst.Host, Path: target}.String()+" are one file, so the copy would land on the file it copies")
		case rel == relInside && info.isDir:
			return "", permanent(ErrVerbInvalidParams, "a folder cannot be copied into itself: "+j.dst.String())
		}
	}
	key := busyKey(j.dst.Host, named)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.order {
		o := m.jobs[id]
		if o != j && o.dst.Host == j.dst.Host && !transferEnded(o.getState()) && busyKey(o.dst.Host, o.busyTarget()) == key {
			return "", permanent(ErrVerbBusy, "another copy writes "+target+" now: "+o.id)
		}
	}
	j.set(func(j *transferJob) { j.target, j.namedTarget = target, named })
	return target, nil
}

func keepAction(policy string) string {
	switch policy {
	case "replace", "keep-both", "skip":
		return policy
	case "ask":
		return "skip"
	}
	return "fail"
}

func (m *transferManager) attemptFile(ctx context.Context, j *transferJob, src, dst fileEnd, info statResult, target string) error {
	name := transferName(j.src.Path)
	j.set(func(j *transferJob) {
		j.size, j.files, j.isDir = info.size, 1, false
		j.current = name
	})
	existing, err := dst.stat(ctx, target)
	if err != nil {
		return classify(err)
	}
	policy := j.opts.Conflict
	if policy == "merge" {
		policy = j.opts.Each
	}
	action := keepAction(policy)
	if existing.protected != "" {
		if !j.opts.Human || policy != "ask" || existing.isDir {
			return permanent(ErrVerbForbidden, "This path is protected. Copy the file from Files and confirm the path.")
		}
		got, err := m.ask(ctx, j, []ConflictItem{{Rel: name, Path: existing.protected, Protected: true, Existing: existing.exists}})
		if err != nil {
			return err
		}
		if got[name] != "replace" {
			j.set(func(j *transferJob) { j.conflictsSkipped = 1 })
			return nil
		}
		dst.confirmed = existing.protected
		action = "fail"
		if existing.exists {
			action = "replace"
		}
	} else if existing.exists {
		if existing.isDir {
			return permanent(ErrVerbFileExists, j.dst.Host+":"+target+" is a folder, so the file cannot go there")
		}
		if existing.link == nil && existing.size == info.size {
			same, sum, err := m.sameFile(ctx, src, dst, src.source, target)
			if err != nil {
				return classify(err)
			}
			if same {
				j.set(func(j *transferJob) {
					j.same, j.filesDone, j.hash, j.verified, j.final = 1, 1, sum, true, target
				})
				j.done.Store(info.size)
				m.fileEvent(j, name, "same", sum, "", "")
				if j.opts.Move {
					if err := m.checkMoveApart(ctx, j, src, target, true); err != nil {
						return err
					}
					if err := src.remove(ctx, j.src.Path, false); err != nil {
						return sourceKept(err)
					}
				}
				return nil
			}
		}
		switch policy {
		case "replace", "keep-both":
			action = policy
		case "skip":
			j.set(func(j *transferJob) { j.conflictsSkipped = 1 })
			m.fileEvent(j, name, "skipped", "", ErrVerbFileExists, "")
			return nil
		case "ask":
			got, err := m.ask(ctx, j, []ConflictItem{{Rel: name, Path: target, SrcSize: info.size, SrcMTime: info.mtime, DstSize: existing.size, DstMTime: existing.mtime}})
			if err != nil {
				return err
			}
			action = got[name]
			if action == "skip" {
				j.set(func(j *transferJob) { j.conflictsSkipped = 1 })
				m.fileEvent(j, name, "skipped", "", ErrVerbFileExists, "")
				return nil
			}
		default:
			return permanent(ErrVerbFileExists, j.dst.Host+":"+target+" already exists")
		}
	}
	if j.opts.Mkdir && !existing.exists {
		dir := path.Dir(target)
		if dst.local() {
			dir = filepath.Dir(target)
		}
		if err := dst.mkdir(ctx, dir); err != nil {
			return classify(err)
		}
	}
	got, skipped, sum, err := m.copyWithPart(ctx, j, src, dst, fileCopy{
		rel: name, from: src.source, to: target, size: info.size, conflict: action,
		perm: info.perm, mtime: info.mtime, srcMTime: info.mtime,
	})
	if err != nil {
		if !existing.exists && !dst.local() && !j.opts.Mkdir && j.opts.Place != "into" && VerbErrCode(err) == ErrVerbNoFile {
			dir := path.Dir(target)
			if st, check := dst.stat(ctx, dir); check == nil && !st.exists {
				return permanent(ErrVerbNoFile, missingCopyFolder(Endpoint{Host: j.dst.Host, Path: dir}.String()))
			}
		}
		return classify(err)
	}
	if skipped {
		j.set(func(j *transferJob) {
			if policy == "ask" {
				j.conflictsLeft = 1
			} else {
				j.conflictsSkipped = 1
			}
		})
		m.fileEvent(j, name, "conflict", "", ErrVerbFileExists, "")
		return nil
	}
	j.set(func(j *transferJob) { j.final = got; j.filesDone = 1 })
	m.fileEvent(j, name, "done", sum, "", "")
	if j.opts.Move {
		if err := m.checkMoveApart(ctx, j, src, got, false); err != nil {
			return err
		}
		if err := src.remove(ctx, j.src.Path, false); err != nil {
			return sourceKept(err)
		}
	}
	return nil
}

func (m *transferManager) checkMoveHolds(ctx context.Context, j *transferJob, src, dst fileEnd, target string) error {
	if !j.opts.Move {
		return nil
	}
	from, err := src.holdOn(ctx, j.src.Path)
	if err != nil {
		return classify(err)
	}
	to, err := dst.holdOn(ctx, target)
	if err != nil {
		return classify(err)
	}
	if verr := cmp.Or(twoHolds(from, to, j.src.Host != j.dst.Host), from.refused(), to.refused()); verr != nil {
		return permanent(verr.Code, verr.Message)
	}
	return nil
}

func sourceKept(err error) error {
	err = classify(err)
	if te, ok := errors.AsType[*transferError](err); ok && (te.code == ErrVerbHeld || te.code == ErrVerbStaleHold) {
		te.msg += " The copy is done, but tuios stopped before it removed all of the source."
	}
	return err
}

func (m *transferManager) checkMoveApart(ctx context.Context, j *transferJob, src fileEnd, target string, sameBytes bool) error {
	if j.src.Host != j.dst.Host {
		return nil
	}
	rel, known, err := src.relation(ctx, j.src.Path, target)
	if err != nil {
		return classify(err)
	}
	switch {
	case !known && sameBytes:
		return permanent(ErrVerbInvalidParams, j.src.Host+" runs an older tuios that cannot tell whether "+j.src.Path+" and "+target+" are one file. The copy is there, and the original stays. Update tuios on "+j.src.Host+" to move it.")
	case known && rel != relApart:
		return permanent(ErrVerbInvalidParams, j.src.String()+" and "+Endpoint{Host: j.dst.Host, Path: target}.String()+" are one file. The move keeps it.")
	}
	return nil
}

func (m *transferManager) sameFile(ctx context.Context, src, dst fileEnd, a, b string) (bool, string, error) {
	type res struct {
		sum string
		err error
	}
	theirs := make(chan res, 1)
	go func() {
		sum, err := dst.hash(ctx, b, 0, -1)
		theirs <- res{sum, err}
	}()
	ours, err := src.hash(ctx, a, 0, -1)
	t := <-theirs
	if err != nil {
		return false, "", err
	}
	if t.err != nil {
		return false, "", t.err
	}
	return ours == t.sum, ours, nil
}

type fileTask struct {
	e      WalkEntry
	action string
}

func (m *transferManager) attemptDir(ctx context.Context, j *transferJob, src, dst fileEnd, info statResult, target string) error {
	j.mu.Lock()
	final := j.final
	j.mu.Unlock()
	merging := final != ""
	links := dst.local()
	dstPath := target
	if final != "" {
		dstPath = final
		if !links {
			st, err := dst.stat(ctx, dstPath)
			if err != nil {
				return classify(err)
			}
			links = st.links
		}
	} else {
		existing, err := dst.stat(ctx, dstPath)
		if err != nil {
			return classify(err)
		}
		links = links || existing.links
		if existing.exists {
			if existing.link != nil {
				return permanent(ErrVerbForbidden, copyFolderLink(dstPath))
			}
			if !existing.isDir {
				return permanent(ErrVerbFileExists, j.dst.Host+":"+dstPath+" is a file, so the folder cannot go there")
			}
			switch j.opts.Conflict {
			case "keep-both":
				dstPath, err = dst.freeName(ctx, dstPath)
				if err != nil {
					return classify(err)
				}
			case "replace", "merge", "skip", "ask":
				merging = true
			default:
				return permanent(ErrVerbFileExists, j.dst.String()+" already exists")
			}
		}
		j.set(func(j *transferJob) { j.final = dstPath })
	}
	each := j.opts.Each
	if each == "" {
		switch j.opts.Conflict {
		case "skip", "ask", "keep-both", "replace":
			each = j.opts.Conflict
		case "merge":
			each = "replace"
		default:
			each = "skip"
		}
	}

	links = links && info.links && !j.opts.Move
	w, err := src.walk(ctx, src.source, links)
	if err != nil {
		return classify(err)
	}
	entries, total := w.entries, w.total
	for _, s := range w.skipped {
		if !safeRel(s.Rel) {
			return permanent(ErrVerbInvalidParams, j.src.String()+" names an item outside the folder: "+echoName(s.Rel)+". Nothing outside the folder was written.")
		}
	}
	files := 0
	for _, e := range entries {
		if e.Link != nil && (!links || e.Dir || e.Size != 0 || len(e.Link) == 0) {
			return permanent(ErrVerbInvalidParams, "The source sent an invalid symbolic link. Check the source folder.")
		}
		if !safeRel(e.Rel) {
			return permanent(ErrVerbInvalidParams, j.src.String()+" names a file outside the folder: "+echoName(e.Rel)+". Nothing outside the folder was written.")
		}
		if !e.Dir {
			files++
		}
	}
	j.set(func(j *transferJob) {
		j.size, j.files, j.isDir = total, files, true
		j.skipped, j.skippedCount, j.denied = w.skipped, w.skippedCount, w.denied
	})
	if w.denied > 0 {
		LogBasic("Transfer %s leaves out %d items of %s that a linked machine may not read", j.id, w.denied, j.src)
	}
	if w.skippedCount > 0 {
		LogBasic("Transfer %s does not copy %d items of %s that are not files or folders, such as links", j.id, w.skippedCount, j.src)
	}
	if err := dst.mkdir(ctx, dstPath); err != nil {
		return classify(err)
	}

	var base int64
	var dirs []string
	var todo []WalkEntry
	j.mu.Lock()
	for _, e := range entries {
		switch {
		case e.Dir:
			dirs = append(dirs, e.Rel)
		case j.finished[e.Rel]:
			base += e.Size
		default:
			todo = append(todo, e)
		}
	}
	j.mu.Unlock()
	j.done.Store(base)

	tasks, extra, err := m.checkAhead(ctx, j, src, dst, dstPath, todo, merging, each)
	if err != nil {
		return err
	}
	base += extra
	j.done.Store(base)

	var small, large []fileTask
	for _, t := range tasks {
		if t.e.Size <= treeSmallMax {
			small = append(small, t)
		} else {
			large = append(large, t)
		}
	}
	perm := func(e WalkEntry) uint32 {
		if j.opts.Private || j.opts.NoPerms {
			return 0
		}
		return e.Perm
	}
	mtime := func(e WalkEntry) int64 {
		if j.opts.NoTimes {
			return 0
		}
		return e.MTime
	}

	var failed []treeResult
	if len(small) > 0 || len(dirs) > 0 {
		if err := m.linkAllowed(j); err != nil {
			return err
		}
		res, err := m.treeCopy(ctx, j, src, dst, src.source, dstPath, dirs, small, perm, mtime)
		var ve *VerbCallError
		if errors.As(err, &ve) && ve.Code == ErrVerbUnknownVerb {
			LogBasic("Transfer %s: a far daemon has no tree stream, so each file goes by itself", j.id)
			for _, d := range dirs {
				if err := dst.mkdir(ctx, joinRemote(dstPath, d)); err != nil {
					return classify(err)
				}
			}
			for _, task := range small {
				if task.e.Link != nil {
					j.skipLink(task.e.Rel)
				} else {
					large = append(large, task)
				}
			}
			res, err = nil, nil
		}
		if err != nil {
			return classify(err)
		}
		for _, r := range res {
			if r.code == ErrVerbBusy {
				return &transferError{code: r.code, msg: r.msg, retry: true}
			}
			if r.code == ErrVerbHashMismatch {
				for _, t := range small {
					if t.e.Rel == r.rel {
						if t.e.Link != nil {
							failed = append(failed, r)
							break
						}
						large = append(large, t)
						break
					}
				}
				continue
			}
			failed = append(failed, r)
		}
	}
	for _, t := range large {
		if err := m.linkAllowed(j); err != nil {
			return err
		}
		e := t.e
		fc := fileCopy{
			rel: e.Rel, from: joinRemote(src.source, e.Rel), to: joinRemote(dstPath, e.Rel),
			size: e.Size, base: j.done.Load(), conflict: t.action, perm: perm(e), mtime: mtime(e), srcMTime: e.MTime,
		}
		_, skipped, sum, err := m.copyWithPart(ctx, j, src, dst, fc)
		if err != nil {
			c := classify(err)
			var te *transferError
			if errors.As(c, &te) && !te.retry && te.code != ErrVerbHashMismatch && ctx.Err() == nil {
				m.abortParts(j)
				failed = append(failed, treeResult{rel: e.Rel, code: te.code, msg: te.msg})
				m.fileEvent(j, e.Rel, "failed", "", te.code, te.msg)
				continue
			}
			return c
		}
		j.done.Store(fc.base + e.Size)
		m.noteFileResult(j, e.Rel, each, skipped, sum)
	}
	j.done.Store(total)
	if len(failed) > 0 {
		j.set(func(j *transferJob) { j.failedFiles = len(failed) })
		first := failed[0]
		isDir := make(map[string]bool, len(dirs))
		for _, d := range dirs {
			isDir[d] = true
		}
		nf := 0
		for _, f := range failed {
			if !isDir[f.rel] {
				nf++
			}
		}
		msg := fmt.Sprintf("%d of %d files did not copy. The first: %s", nf, files, first.msg)
		if len(failed) == 1 {
			msg = first.msg
		}
		return permanent(first.code, msg)
	}
	if j.opts.Move {
		j.mu.Lock()
		var carried []WalkEntry
		for _, e := range entries {
			if e.Dir || j.finished[e.Rel] {
				carried = append(carried, e)
			}
		}
		same := j.same > 0
		j.mu.Unlock()
		if err := m.checkMoveApart(ctx, j, src, dstPath, same); err != nil {
			return err
		}
		left, err := removeMoved(ctx, src, j.src.Path, carried)
		if err != nil {
			return sourceKept(err)
		}
		if left || len(carried) < len(entries) {
			j.set(func(j *transferJob) {
				j.errText = "The copy is done. Some items in " + j.src.String() + " were not copied, such as links, pipes, skipped files or new files, so they stay there."
			})
		}
	}
	return nil
}

func (m *transferManager) noteFileResult(j *transferJob, rel, each string, skipped bool, sum string) {
	if skipped {
		j.set(func(j *transferJob) {
			if each == "ask" {
				j.conflictsLeft++
			} else {
				j.conflictsSkipped++
			}
		})
		m.fileEvent(j, rel, "conflict", "", ErrVerbFileExists, "")
		return
	}
	j.set(func(j *transferJob) {
		j.finished[rel] = true
		j.filesDone = len(j.finished)
	})
	m.fileEvent(j, rel, "done", sum, "", "")
	m.saveFinished(j)
}

func (m *transferManager) checkAhead(ctx context.Context, j *transferJob, src, dst fileEnd, dstPath string, todo []WalkEntry, merging bool, each string) ([]fileTask, int64, error) {
	tasks := make([]fileTask, 0, len(todo))
	if !merging {
		for _, e := range todo {
			tasks = append(tasks, fileTask{e: e, action: keepAction(each)})
		}
		return tasks, 0, nil
	}
	rels := make([]string, len(todo))
	for i, e := range todo {
		rels[i] = e.Rel
	}
	there, err := dst.check(ctx, dstPath, rels, false)
	if err != nil {
		return nil, 0, classify(err)
	}
	var sameSize []string
	for i, e := range todo {
		t := there[i]
		if t.Exists && ((e.Link == nil && t.Kind == "file" && t.Size == e.Size) || (e.Link != nil && t.Kind == "symlink")) {
			sameSize = append(sameSize, e.Rel)
		}
	}
	srcSums, dstSums := map[string]string{}, map[string]string{}
	if len(sameSize) > 0 {
		type res struct {
			out []FileCheck
			err error
		}
		theirs := make(chan res, 1)
		go func() {
			out, err := dst.check(ctx, dstPath, sameSize, true)
			theirs <- res{out, err}
		}()
		ours, err := src.check(ctx, src.source, sameSize, true)
		t := <-theirs
		if err != nil {
			return nil, 0, classify(err)
		}
		if t.err != nil {
			return nil, 0, classify(t.err)
		}
		for i, rel := range sameSize {
			if i < len(ours) {
				srcSums[rel] = ours[i].SHA256
			}
			if i < len(t.out) {
				dstSums[rel] = t.out[i].SHA256
			}
		}
	}
	var extra int64
	var asks []ConflictItem
	conflicted := map[string]WalkEntry{}
	for i, e := range todo {
		t := there[i]
		switch {
		case !t.Exists:
			tasks = append(tasks, fileTask{e: e, action: keepAction(each)})
			continue
		case t.Kind != "file" && !(t.Kind == "symlink" && e.Link != nil):
			extra += e.Size
			j.set(func(j *transferJob) { j.conflictsLeft++ })
			m.fileEvent(j, e.Rel, "conflict", "", ErrVerbFileExists, "a "+t.Kind+" is in the way")
			continue
		}
		if sum := srcSums[e.Rel]; sum != "" && sum == dstSums[e.Rel] {
			extra += e.Size
			j.set(func(j *transferJob) {
				j.same++
				j.finished[e.Rel] = true
				j.filesDone = len(j.finished)
			})
			m.fileEvent(j, e.Rel, "same", sum, "", "")
			continue
		}
		switch each {
		case "replace", "keep-both":
			tasks = append(tasks, fileTask{e: e, action: each})
		case "skip":
			extra += e.Size
			j.set(func(j *transferJob) { j.conflictsSkipped++ })
			m.fileEvent(j, e.Rel, "skipped", "", ErrVerbFileExists, "")
		default:
			conflicted[e.Rel] = e
			asks = append(asks, ConflictItem{Rel: e.Rel, Path: joinRemote(dstPath, e.Rel), SrcSize: e.Size, SrcMTime: e.MTime, DstSize: t.Size, DstMTime: t.MTime})
		}
	}
	m.saveFinished(j)
	if len(asks) > 0 {
		got, err := m.ask(ctx, j, asks)
		if err != nil {
			return nil, 0, err
		}
		for _, a := range asks {
			e := conflicted[a.Rel]
			switch choice := got[a.Rel]; choice {
			case "replace", "keep-both":
				tasks = append(tasks, fileTask{e: e, action: choice})
			default:
				extra += e.Size
				j.set(func(j *transferJob) { j.conflictsSkipped++ })
				m.fileEvent(j, e.Rel, "skipped", "", ErrVerbFileExists, "")
			}
		}
	}
	return tasks, extra, nil
}

func (m *transferManager) ask(ctx context.Context, j *transferJob, items []ConflictItem) (map[string]string, error) {
	out := make(map[string]string, len(items))
	j.mu.Lock()
	j.protectedAnswer = ""
	for {
		var pending []ConflictItem
		for _, it := range items {
			switch {
			case it.Protected && j.protectedAnswer != "":
				out[it.Rel], j.protectedAnswer = j.protectedAnswer, ""
			case !it.Protected && j.answers[it.Rel] != "":
				out[it.Rel] = j.answers[it.Rel]
			case !it.Protected && j.answerAll != "":
				out[it.Rel] = j.answerAll
			default:
				pending = append(pending, it)
			}
		}
		if len(pending) == 0 {
			wasConflict := j.state == transferConflict
			j.pending = nil
			if wasConflict {
				j.to(transferRunning)
			}
			j.mu.Unlock()
			if wasConflict {
				m.note(j, false)
			}
			return out, nil
		}
		j.pending = pending
		was := j.state
		if !j.to(transferConflict) {
			j.mu.Unlock()
			return nil, ctx.Err()
		}
		j.mu.Unlock()
		if was != transferConflict {
			LogBasic("Transfer %s waits for an answer about %d files that are there and differ", j.id, len(pending))
			m.note(j, false)
		}
		select {
		case <-j.answered:
			j.mu.Lock()
		case <-ctx.Done():
			j.set(func(j *transferJob) {
				if j.state == transferConflict {
					j.to(transferRunning)
				}
			})
			return nil, ctx.Err()
		}
	}
}

func removeMoved(ctx context.Context, src fileEnd, root string, entries []WalkEntry) (bool, error) {
	gone := func(err error) bool {
		if errors.Is(err, fs.ErrNotExist) {
			return true
		}
		var ve *VerbCallError
		return errors.As(err, &ve) && ve.Code == ErrVerbNoFile
	}
	var files, dirs []string
	for _, e := range entries {
		if e.Dir {
			dirs = append(dirs, joinRemote(root, e.Rel))
		} else {
			files = append(files, joinRemote(root, e.Rel))
		}
	}
	if err := src.removeEach(ctx, files, func(err error) error {
		if gone(err) {
			return nil
		}
		return err
	}); err != nil {
		return false, err
	}
	slices.Reverse(dirs)
	left := false
	if err := src.removeEach(ctx, append(dirs, root), func(err error) error {
		if err == nil || gone(err) {
			return nil
		}
		left = true
		return ctx.Err()
	}); err != nil {
		return false, err
	}
	return left, nil
}

func safeRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, "\x00\\:") {
		return false
	}
	for part := range strings.SplitSeq(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return filepath.IsLocal(filepath.FromSlash(rel))
}

func joinRemote(dir, rel string) string {
	return strings.TrimSuffix(dir, "/") + "/" + filepath.ToSlash(rel)
}

type fileCopy struct {
	rel      string
	from, to string
	size     int64
	base     int64
	conflict string
	label    string
	perm     uint32
	mtime    int64
	srcMTime int64
}

var emptySHA256 = func() string { s := sha256.Sum256(nil); return hex.EncodeToString(s[:]) }()

func (m *transferManager) copyFile(ctx context.Context, j *transferJob, src, dst fileEnd, fc fileCopy) (string, bool, string, error) {
	if dst.confirmed == "" && m.rangesWanted(j, src, dst, fc) {
		got, skipped, sum, err := m.copyRanges(ctx, j, src, dst, fc)
		if !errors.Is(err, errNoRanges) {
			return got, skipped, sum, err
		}
	}
	part, err := dst.partSize(ctx, fc.to, j.id)
	if err != nil {
		return "", false, "", err
	}
	size := fc.size
	offset := int64(0)
	if part > 0 && part <= size {
		n := min(part, int64(transferTailCheck))
		a, aerr := src.hash(ctx, fc.from, part-n, n)
		b, berr := dst.partHash(ctx, fc.to, j.id, part-n, n)
		if aerr != nil {
			return "", false, "", aerr
		}
		if berr == nil && a == b {
			offset = part
		}
	}
	var srcHash chan hashResult
	if offset > 0 {
		j.set(func(j *transferJob) {
			j.resumedAt = fc.base + offset
			j.resumes++
		})
		LogBasic("Transfer %s resumes %s at byte %d of %d", j.id, fc.from, offset, size)
		srcHash = make(chan hashResult, 1)
		go func() {
			hctx, cancel := context.WithTimeout(ctx, transferHashTimeout)
			defer cancel()
			sum, err := src.hash(hctx, fc.from, 0, -1)
			srcHash <- hashResult{sum, err}
		}()
	}
	j.set(func(j *transferJob) {
		j.current, j.curBase, j.curSize = fc.rel, fc.base, size
	})
	j.done.Store(fc.base + offset)
	j.sample()

	sum := ""
	known := ""
	if offset < size || size == 0 {
		in, err := src.openRead(ctx, fc.from, offset, !src.local() && j.compressionWanted() && compressibleName(fc.from))
		if err != nil {
			return "", false, "", err
		}
		if fc.srcMTime > 0 && (in.size != size || in.mtime != fc.srcMTime) {
			_ = in.Close()
			return "", false, "", permanent(ErrVerbSourceChanged, echoName(fc.from)+" changed while it was copied. Copy it again when it is not being written.")
		}
		zOut := false
		if !dst.local() && j.compressionWanted() {
			if f, ok := in.r.(*os.File); ok {
				zOut = compressibleFile(f, fc.from, size-offset, offset)
			} else {
				zOut = in.compressed
			}
		}
		written, err := m.writeTurn(ctx, j, dst)
		if err != nil {
			_ = in.Close()
			return "", false, "", err
		}
		defer written()
		w, finish, err := dst.openWrite(ctx, fc.to, j.id, offset, size-offset, zOut)
		if err != nil {
			_ = in.Close()
			return "", false, "", err
		}
		stop := context.AfterFunc(ctx, func() {
			_ = in.Close()
			_ = w.Close()
		})
		h := sha256.New()
		body := io.Reader(io.LimitReader(in, size-offset))
		if offset == 0 {
			body = io.TeeReader(body, h)
		}
		var out io.Writer = w
		var fw interface {
			io.Writer
			Close() error
		}
		if zOut {
			f := getFlateWriter(w)
			fw, out = f, f
			defer putFlateWriter(f)
		}
		pw := &progressWriter{w: out, j: j, m: m, ctx: ctx}
		n, cerr := io.CopyBuffer(pw, body, make([]byte, min(256<<10, size-offset+1)))
		if cerr == nil && fw != nil {
			cerr = fw.Close()
		}
		if cerr == nil && n < size-offset {
			cerr = io.ErrUnexpectedEOF
		}
		var theirs string
		if cerr == nil && offset == 0 {
			theirs, cerr = in.trailer()
		}
		stop()
		_ = in.Close()
		if cerr != nil {
			_ = w.Close()
			if ctx.Err() != nil {
				return "", false, "", ctx.Err()
			}
			return "", false, "", cerr
		}
		err = finish()
		written()
		if err != nil {
			return "", false, "", err
		}
		if offset == 0 {
			sum = hex.EncodeToString(h.Sum(nil))
			if theirs != "" && theirs != sum {
				_ = dst.abort(ctx, fc.to, j.id)
				return "", false, "", permanent(ErrVerbHashMismatch, "the bytes of "+echoName(fc.rel)+" that arrived are not the bytes "+src.name()+" read")
			}
			if dst.local() {
				known = sum
			}
		}
	}

	return m.finishFile(ctx, j, src, dst, fc, j.id, sum, known, srcHash)
}

func (m *transferManager) finishFile(ctx context.Context, j *transferJob, src, dst fileEnd, fc fileCopy, id, sum, known string, srcHash <-chan hashResult) (string, bool, string, error) {
	size := fc.size
	transferTestHold(j.id)
	j.set(func(j *transferJob) {
		j.to(transferVerifying)
		j.done.Store(fc.base + size)
	})
	m.note(j, false)
	if srcHash != nil {
		var h hashResult
		select {
		case h = <-srcHash:
		case <-ctx.Done():
			return "", false, "", ctx.Err()
		}
		if h.err != nil {
			return "", false, "", h.err
		}
		sum = h.sum
	}
	if sum == "" {
		sum = emptySHA256
	}
	if fc.srcMTime > 0 && size > treeSmallMax {
		st, err := src.stat(ctx, fc.from)
		if err != nil {
			return "", false, "", err
		}
		if st.size != size || st.mtime != fc.srcMTime {
			_ = dst.abort(ctx, fc.to, id)
			return "", false, "", permanent(ErrVerbSourceChanged, echoName(fc.from)+" changed while it was copied. Copy it again when it is not being written.")
		}
	}
	label := fc.label
	if label == "" {
		label = j.opts.Label
	}
	if err := ctx.Err(); err != nil {
		return "", false, "", err
	}
	got, skipped, err := dst.commit(ctx, fc.to, id, sum, fc.conflict, fc.perm, fc.mtime, label, known)
	if err != nil {
		return "", false, "", err
	}
	j.set(func(j *transferJob) {
		j.hash, j.verified = sum, true
		if j.state == transferVerifying {
			j.to(transferRunning)
		}
	})
	m.note(j, false)
	return got, skipped, sum, nil
}

type hashResult struct {
	sum string
	err error
}

type progressWriter struct {
	w   io.Writer
	j   *transferJob
	m   *transferManager
	ctx context.Context
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.j.moved(p.ctx, p.m, n)
	return n, err
}

func (j *transferJob) moved(ctx context.Context, m *transferManager, n int) {
	j.done.Add(int64(n))
	j.sample()
	m.progress(j)
	j.limiter.wait(ctx, n)
	transferTestHoldPart(ctx, j)
}

func transferTestHoldPart(ctx context.Context, j *transferJob) {
	path := testknob.String("transfer_hold")
	if path == "" {
		return
	}
	j.mu.Lock()
	size := j.size
	j.mu.Unlock()
	if j.done.Load()*4 < size {
		return
	}
	for {
		if _, err := os.Stat(path); err != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (j *transferJob) ack(n int64) {
	if n <= 0 {
		return
	}
	j.acked.Add(n)
	j.sample()
}

type rateLimiter struct {
	rate  int64
	start time.Time
	sent  int64
}

func (l *rateLimiter) wait(ctx context.Context, n int) {
	if l.rate <= 0 {
		return
	}
	if l.start.IsZero() {
		l.start = time.Now()
	}
	l.sent += int64(n)
	due := l.start.Add(time.Duration(float64(l.sent) / float64(l.rate) * float64(time.Second)))
	if d := time.Until(due); d > 0 {
		t := time.NewTimer(d)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
		}
	}
}

const (
	rateWindow   = 5 * time.Second
	rateInterval = 200 * time.Millisecond
)

func (j *transferJob) sample() {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	s := rateSample{at: now, acked: j.acked.Load()}
	if n := len(j.samples); n > 0 && now.Sub(j.started)/rateInterval == j.samples[n-1].at.Sub(j.started)/rateInterval {
		j.samples[n-1] = s
		return
	}
	j.samples = append(j.samples, s)
	for len(j.samples) > 1 && now.Sub(j.samples[1].at) >= rateWindow {
		j.samples = j.samples[1:]
	}
}

func (j *transferJob) rateLocked() float64 {
	now := time.Now()
	n := len(j.samples)
	elapsed := min(now.Sub(j.started), rateWindow)
	if n == 0 || elapsed < rateInterval || now.Sub(j.samples[n-1].at) > 3*time.Second {
		return 0
	}
	var before int64
	for _, s := range j.samples {
		if now.Sub(s.at) < rateWindow {
			break
		}
		before = s.acked
	}
	return float64(j.samples[n-1].acked-before) / elapsed.Seconds()
}

// TransferRow is one job in transfer-list.
type TransferRow struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Src   Endpoint `json:"src"`
	Dst   Endpoint `json:"dst"`
	Final string   `json:"final,omitempty"`
	// Target is where the copy goes, once the first attempt read the
	// destination.
	Target string `json:"target,omitempty"`
	Kind   string `json:"kind"`
	Move   bool   `json:"move,omitempty"`
	State  string `json:"state"`
	Size   int64  `json:"size"`
	Done   int64  `json:"done"`
	// Wire is the bytes that crossed a link, fewer than Done when they were
	// compressed.
	Wire      int64   `json:"wire,omitempty"`
	Rate      float64 `json:"rate"`
	ETAms     int64   `json:"eta_ms,omitempty"`
	Files     int     `json:"files"`
	FilesDone int     `json:"files_done"`
	Current   string  `json:"current,omitempty"`
	// CurrentDone and CurrentSize are the bytes of the file in flight.
	CurrentDone int64  `json:"current_done,omitempty"`
	CurrentSize int64  `json:"current_size,omitempty"`
	Error       string `json:"error,omitempty"`
	Code        string `json:"code,omitempty"`
	ResumedFrom int64  `json:"resumed_from,omitempty"`
	Resumes     int    `json:"resumes,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Verified    bool   `json:"verified,omitempty"`
	Created     int64  `json:"created"`
	Started     int64  `json:"started,omitempty"`
	Ended       int64  `json:"ended,omitempty"`
	RetryInMs   int64  `json:"retry_in_ms,omitempty"`
	// Skipped counts what a folder copy did not carry: links, pipes,
	// sockets and devices. SkippedItems names the first of them.
	Skipped      int           `json:"skipped,omitempty"`
	SkippedItems []SkippedItem `json:"skipped_items,omitempty"`
	// Denied counts the entries of a folder copy that were left out because
	// a linked machine may not read them: keys, credentials, shell start
	// files. A folder counts once. They are not named.
	Denied int `json:"denied,omitempty"`
	// Same counts the files that were there with the same bytes, which were
	// not copied again.
	Same int `json:"same,omitempty"`
	// ConflictsSkipped counts the files that were there and differed, which
	// skip left as they were. ConflictsLeft counts those that appeared
	// during a copy that asks, which were left too.
	ConflictsSkipped int `json:"conflicts_skipped,omitempty"`
	ConflictsLeft    int `json:"conflicts_left,omitempty"`
	// Conflicts is the files that wait for an answer in state conflict, the
	// first of ConflictCount.
	Conflicts     []ConflictItem `json:"conflicts,omitempty"`
	ConflictCount int            `json:"conflict_count,omitempty"`
	// FailedFiles counts the files of a folder copy that did not copy.
	FailedFiles int `json:"failed_files,omitempty"`
	// Pane names the pane that started the copy, and PaneSession its
	// session.
	Pane        string `json:"pane,omitempty"`
	PaneSession string `json:"pane_session,omitempty"`
	// Relay is set while the copy is slow and Tailscale says that a relay
	// carries it. A copy that ended keeps what it had.
	Relay *TransferRelay `json:"relay,omitempty"`
}

func (j *transferJob) row() TransferRow {
	j.mu.Lock()
	defer j.mu.Unlock()
	r := TransferRow{
		ID: j.id, Name: transferName(j.src.Path), Src: j.src, Dst: j.dst, Final: j.final, Target: cmp.Or(j.namedTarget, j.target),
		Kind: "file", Move: j.opts.Move, State: j.state, Size: j.size, Done: j.done.Load(), Wire: j.wire.Load(),
		Files: j.files, FilesDone: j.filesDone, Current: j.current,
		Error: j.errText, Code: j.errCode, ResumedFrom: j.resumedAt, Resumes: j.resumes,
		SHA256: j.hash, Verified: j.verified, Created: j.created.UnixMilli(),
		Skipped: j.skippedCount, SkippedItems: j.skipped, Denied: j.denied,
		Same: j.same, ConflictsSkipped: j.conflictsSkipped, ConflictsLeft: j.conflictsLeft,
		ConflictCount: len(j.pending), FailedFiles: j.failedFiles,
		Pane: j.opts.Pane, PaneSession: j.opts.PaneSession, Relay: j.relay,
	}
	if j.isDir {
		r.Kind = "dir"
		r.SHA256, r.Verified = "", j.state == transferDone && j.failedFiles == 0
	}
	if len(j.pending) > 0 {
		r.Conflicts = j.pending[:min(len(j.pending), transferConflictsShown)]
	}
	if j.current != "" && j.curSize > 0 && !transferEnded(j.state) {
		r.CurrentSize = j.curSize
		r.CurrentDone = min(max(r.Done-j.curBase, 0), j.curSize)
	}
	if j.state == transferRunning || j.state == transferVerifying {
		r.Rate = j.rateLocked()
		if r.Rate > 0 && r.Size > r.Done && len(j.samples) > 0 && time.Since(j.samples[0].at) >= 2*time.Second {
			r.ETAms = int64(float64(r.Size-r.Done) / r.Rate * 1000)
		}
	}
	if j.state == transferWaiting && !j.retryAt.IsZero() {
		r.RetryInMs = max(time.Until(j.retryAt).Milliseconds(), 0)
	}
	if !j.started.IsZero() {
		r.Started = j.started.UnixMilli()
	}
	if !j.ended.IsZero() {
		r.Ended = j.ended.UnixMilli()
	}
	return r
}

func (m *transferManager) jobsNewestFirst() []*transferJob {
	m.mu.Lock()
	m.pruneLocked()
	jobs := make([]*transferJob, 0, len(m.order))
	for _, id := range m.order {
		jobs = append(jobs, m.jobs[id])
	}
	m.mu.Unlock()
	sort.SliceStable(jobs, func(a, b int) bool { return jobs[a].created.After(jobs[b].created) })
	return jobs
}

func (m *transferManager) rows() []TransferRow {
	jobs := m.jobsNewestFirst()
	out := make([]TransferRow, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, j.row())
	}
	return out
}

func (d *Daemon) checkEndpoint(name string, e *Endpoint) *verbError {
	if e.Path == "" && name == "dst" {
		if e.Host == federation.LocalHostName {
			e.Host = ""
		}
		if e.Host == "" {
			return nil
		}
		return d.checkHostParam(e.Host)
	}
	if e.Path == "" {
		return invalidParam(name+".path", name+" needs a path")
	}
	if e.Host == federation.LocalHostName {
		e.Host = ""
	}
	if e.Host == "" {
		p, verr := expandPath(e.Path)
		if verr != nil {
			return verr
		}
		e.Path = p
		return nil
	}
	if !IsHostPath(e.Path) {
		return invalidParam(name+".path", "give an absolute path, or one that starts with ~")
	}
	if strings.ContainsRune(e.Path, 0) {
		return invalidParam(name+".path", "a path cannot hold a NUL byte")
	}
	return d.checkHostParam(e.Host)
}

// IsHostPath reports whether p can name a path on a host whose system this
// machine does not know: absolute on Unix ("/..."), under its home ("~..."),
// or a Windows drive path ("C:\..." or "C:/..."). It is only a first check.
// The host takes the path through expandPath, which holds it to that host's
// own rules.
func IsHostPath(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || isDrivePath(p)
}

func isDrivePath(p string) bool {
	if len(p) < 3 || p[1] != ':' || (p[2] != '\\' && p[2] != '/') {
		return false
	}
	c := p[0] | 0x20
	return c >= 'a' && c <= 'z'
}

func transferName(p string) string {
	if isDrivePath(p) {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	return path.Base(filepath.ToSlash(p))
}

func thisMachineLabel() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "another machine"
	}
	h, _, _ = strings.Cut(h, ".")
	if checkKeepLabel("from "+h) != nil {
		return "another machine"
	}
	return h
}

func (d *Daemon) transferLinkOf(cs *connState) *transferLink {
	if cs == nil || !cs.viaLink {
		return nil
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return &transferLink{Peer: cs.linkPeer, Keyed: cs.linkPinned || cs.linkKeyed}
}

func (d *Daemon) checkTransferEnds(cs *connState, src, dst Endpoint, move bool) *verbError {
	if cs == nil || !cs.viaLink {
		return nil
	}
	if src.Host == "" {
		if verr := d.checkLinkRead(cs, src.Path); verr != nil {
			return verr
		}
		if move {
			fsys, verr := d.linkWriteFS(cs, src.Path)
			if verr != nil {
				return verr
			}
			fsys.Close()
		}
	}
	if dst.Host == "" {
		fsys, verr := d.linkWriteFS(cs, dst.Path)
		if verr != nil {
			return verr
		}
		fsys.Close()
	}
	return nil
}

func (d *Daemon) fileCaller(cs *connState, nonce *string) bool {
	if cs == nil || d.rig || !d.mayActAsHuman(cs) {
		return false
	}
	if nonce != nil {
		return d.humanNonceHeld(*nonce, cs)
	}
	if cs.viaLink {
		return cs.linkHuman
	}
	return cs.peerPID > 0 && isLocalSocket(cs.conn)
}

func (d *Daemon) verbTransferStart(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Src        Endpoint `json:"src"`
		Dst        Endpoint `json:"dst"`
		Move       bool     `json:"move"`
		Conflict   string   `json:"conflict"`
		Each       string   `json:"each"`
		Place      string   `json:"place"`
		Mkdir      bool     `json:"mkdir"`
		Perms      *bool    `json:"perms"`
		Times      *bool    `json:"times"`
		Compress   *bool    `json:"compress"`
		RateLimit  int64    `json:"rate_limit"`
		KeepSuffix *bool    `json:"keep_from"`
		Hold       string   `json:"hold"`
		SrcHold    string   `json:"src_hold"`
		HumanNonce *string  `json:"human_nonce"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Dst.Path == "" {
		p.Place = "into"
	}
	if p.Place == "auto" && strings.HasSuffix(p.Dst.Path, "/") {
		p.Place = "into"
	}
	if verr := d.checkEndpoint("src", &p.Src); verr != nil {
		return nil, verr
	}
	if verr := d.checkEndpoint("dst", &p.Dst); verr != nil {
		return nil, verr
	}
	switch p.Conflict {
	case "", "fail", "replace", "keep-both", "merge", "skip", "ask":
	default:
		return nil, invalidParam("conflict", "conflict is replace, keep-both, merge, skip, ask or fail", "replace", "keep-both", "merge", "skip", "ask", "fail")
	}
	switch p.Each {
	case "", "replace", "keep-both", "skip", "ask":
	default:
		return nil, invalidParam("each", "each is replace, keep-both, skip or ask", "replace", "keep-both", "skip", "ask")
	}
	switch p.Place {
	case "", "auto", "into", "contents":
	default:
		return nil, invalidParam("place", "place is auto, into or contents, or omit it for the full path of the copy", "auto", "into", "contents")
	}
	if p.RateLimit < 0 {
		return nil, invalidParam("rate_limit", "rate_limit is bytes a second, 0 for none")
	}
	if p.Src == p.Dst {
		return nil, invalidParam("dst", "the copy would land on the file it copies")
	}
	o := transferOptions{
		Move: p.Move, Conflict: p.Conflict, Each: p.Each, Place: p.Place, Mkdir: p.Mkdir, RateLimit: p.RateLimit, Hold: p.Hold, SrcHold: p.SrcHold,
		NoPerms: p.Perms != nil && !*p.Perms, NoTimes: p.Times != nil && !*p.Times, NoCompress: p.Compress != nil && !*p.Compress,
	}
	if p.Src.Host != p.Dst.Host && (p.KeepSuffix == nil || *p.KeepSuffix) {
		from := p.Src.Host
		if from == "" {
			from = thisMachineLabel()
		}
		o.Label = "from " + from
	}
	if p.Dst.Host == "" && p.Dst.Path == "" {
		dir, verr := d.receiveFolder(cs)
		if verr != nil {
			return nil, verr
		}
		p.Dst.Path = dir
	}
	if verr := d.transferGrantStart(cs, &p.Src, &p.Dst, &o); verr != nil {
		return nil, verr
	}
	o.Human = d.fileCaller(cs, p.HumanNonce)
	if verr := d.checkTransferEnds(cs, p.Src, p.Dst, p.Move); verr != nil {
		return nil, verr
	}
	o.Link = d.transferLinkOf(cs)
	probe := &transferJob{opts: o}
	if (p.Conflict == "" || p.Conflict == "fail") && p.Place == "" {
		ctx, cancel := context.WithTimeout(d.ctx, 15*time.Second)
		st, err := d.transfers.end(probe, p.Dst.Host).stat(ctx, p.Dst.Path)
		cancel()
		if err != nil {
			if ve, ok := errors.AsType[*VerbCallError](err); ok {
				return nil, newVerbError(ve.Code, ve.Message)
			}
			return nil, newVerbError(ErrVerbHostUnreachable, err.Error())
		}
		if st.exists {
			return nil, hintedVerbError(ErrVerbFileExists, p.Dst.String()+" already exists", &VerbHint{
				Param:    "conflict",
				Accepted: []string{"replace", "keep-both", "merge", "skip", "ask"},
				Detail:   "Say what to do with the file that is there: replace it, keep both, merge a folder into it, skip what differs, or ask.",
			})
		}
	}
	j, err := d.transfers.start(p.Src, p.Dst, o)
	if err != nil {
		return nil, busyTransferError(err)
	}
	return j.row(), nil
}

func (d *Daemon) verbTransferList(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		ID string `json:"id"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	pane := d.transferGrantPane(cs)
	all := d.transfers.rows()
	rows := all[:0]
	for _, r := range all {
		if pane == "" || r.Pane == pane {
			rows = append(rows, r)
		}
	}
	if p.ID != "" {
		for _, r := range rows {
			if r.ID == p.ID {
				return map[string]any{"transfers": []TransferRow{r}}, nil
			}
		}
		return nil, newVerbError(ErrVerbNoTransfer, "no transfer "+echoName(p.ID))
	}
	active := 0
	for _, r := range rows {
		if !transferEnded(r.State) {
			active++
		}
	}
	return map[string]any{"transfers": rows, "active": active}, nil
}

// ErrVerbNoTransfer is a transfer id the daemon does not hold.
const ErrVerbNoTransfer = "no_transfer"

func busyTransferError(err error) *verbError {
	return verbErrVerb(ErrVerbBusy, "another copy writes this path now: "+err.Error(), "transfer-list", "Nothing was started. Wait for that copy to end, or cancel it with transfer-cancel, then start this one again.")
}

func (d *Daemon) transferJobFor(cs *connState, id string) (*transferJob, *verbError) {
	j := d.transfers.get(id)
	if j == nil {
		return nil, newVerbError(ErrVerbNoTransfer, "no transfer "+echoName(id))
	}
	if pane := d.transferGrantPane(cs); pane != "" && j.opts.Pane != pane {
		return nil, newVerbError(ErrVerbNoTransfer, "no transfer "+echoName(id))
	}
	return j, nil
}

func (m *transferManager) control(j *transferJob, op string) {
	j.mu.Lock()
	state := j.state
	switch op {
	case "cancel", "pause":
		switch {
		case transferEnded(state):
			j.mu.Unlock()
			return
		case j.cancel != nil:
			j.stop = transferStop(op)
			j.cancel()
		case op == "cancel":
			j.to(transferCancelled)
			j.ended = time.Now()
			j.mu.Unlock()
			m.abortParts(j)
			select {
			case j.wake <- struct{}{}:
			default:
			}
			m.note(j, false)
			return
		default:
			j.to(transferPaused)
		}
	case "resume":
		switch state {
		case transferPaused, transferWaiting:
			if state == transferPaused {
				j.to(transferQueued)
			}
			select {
			case j.wake <- struct{}{}:
			default:
			}
		case transferFailed:
			j.reopen()
			j.ended = time.Time{}
			j.errText, j.errCode = "", ""
			j.restarts = 0
			j.failedFiles = 0
			go m.run(j)
		}
	}
	j.mu.Unlock()
	m.note(j, false)
}

func (j *transferJob) answer(rels []string, choice string, all, human bool) *verbError {
	j.mu.Lock()
	defer j.mu.Unlock()
	protected := len(j.pending) > 0 && j.pending[0].Protected
	if protected && (!human || !j.opts.Human) || choice == "replace" && j.opts.Human && !human {
		return newVerbError(ErrVerbForbidden, "Only the person can answer this question. Open Copies to review the file.")
	}
	if protected {
		rel := j.pending[0].Rel
		if !all && (len(rels) != 1 || rels[0] != rel) {
			return invalidParam("rel", "Select the protected file that waits for an answer.")
		}
		j.protectedAnswer = choice
		j.pending = nil
	} else {
		if all {
			j.answerAll = choice
		}
		for _, rel := range rels {
			j.answers[rel] = choice
		}
		j.pending = sortx.DeleteFunc(slices.Clone(j.pending), func(it ConflictItem) bool { return all || j.answers[it.Rel] != "" })
	}
	select {
	case j.answered <- struct{}{}:
	default:
	}
	return nil
}

func transferControl(op string) verbHandler {
	return func(d *Daemon, cs *connState, params json.RawMessage) (any, *verbError) {
		var p struct {
			ID string `json:"id"`
		}
		if verr := decodeParams(params, &p); verr != nil {
			return nil, verr
		}
		j, verr := d.transferJobFor(cs, p.ID)
		if verr != nil {
			return nil, verr
		}
		d.transfers.control(j, op)
		return j.row(), nil
	}
}

func (d *Daemon) verbTransferAnswer(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		ID     string   `json:"id"`
		Rel    string   `json:"rel"`
		Rels   []string `json:"rels"`
		Choice string   `json:"choice"`
		All    bool     `json:"all"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	switch p.Choice {
	case "replace", "keep-both", "skip":
	default:
		return nil, invalidParam("choice", "choice is replace, keep-both or skip", "replace", "keep-both", "skip")
	}
	if p.Rel != "" {
		p.Rels = append(p.Rels, p.Rel)
	}
	if len(p.Rels) == 0 && !p.All {
		return nil, invalidParam("rel", "name the file with rel or rels, or answer every file with all")
	}
	j, verr := d.transferJobFor(cs, p.ID)
	if verr != nil {
		return nil, verr
	}
	if verr := j.answer(p.Rels, p.Choice, p.All, d.fileCaller(cs, nil)); verr != nil {
		return nil, verr
	}
	LogBasic("Transfer %s: %s for %d files (all %v)", j.id, p.Choice, len(p.Rels), p.All)
	return j.row(), nil
}

func (d *Daemon) verbTransferClear(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		IDs []string `json:"ids"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	pane := d.transferGrantPane(cs)
	want := map[string]bool{}
	for _, id := range p.IDs {
		want[id] = true
	}
	m := d.transfers
	m.mu.Lock()
	n := m.dropLocked(func(j *transferJob) bool {
		return transferEnded(j.state) && (pane == "" || j.opts.Pane == pane) && (len(want) == 0 || want[j.id])
	})
	m.mu.Unlock()
	return map[string]any{"cleared": n}, nil
}

func transferVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "transfer-start", scope: scopeDeny, link: needRelay | needFiles, rules: ruleTransfer, handler: (*Daemon).verbTransferStart},
		{name: "transfer-list", scope: scopeDeny, link: needRelay | needFiles, rules: ruleTransfer, handler: (*Daemon).verbTransferList},
		{name: "transfer-cancel", scope: scopeDeny, link: needRelay | needFiles, rules: ruleTransfer, handler: transferControl("cancel")},
		{name: "transfer-pause", scope: scopeDeny, link: needRelay | needFiles, rules: ruleTransfer, handler: transferControl("pause")},
		{name: "transfer-resume", scope: scopeDeny, link: needRelay | needFiles, rules: ruleTransfer, handler: transferControl("resume")},
		{name: "transfer-answer", scope: scopeDeny, link: needRelay | needFiles, rules: ruleTransfer, handler: (*Daemon).verbTransferAnswer},
		{name: "transfer-clear", scope: scopeDeny, link: needRelay | needFiles, rules: ruleTransfer, handler: (*Daemon).verbTransferClear},
	})
}
