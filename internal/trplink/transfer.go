package trplink

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/transport"
)

// ChunkSize is the most file bytes one TransferChunk frame carries.
const ChunkSize = 256 << 10

// Progress gets the bytes done so far and the size of the file.
type Progress func(done, size int64)

// Result says what one transfer did.
type Result struct {
	// Path is the file the receiver wrote. SendFile leaves it empty.
	Path string
	// Offset is the byte the bytes on the link started at. It is above 0 when
	// the receiver held the start of the file from a cut transfer, and it is
	// Size when the receiver held the whole file.
	Offset int64
	// Size is the size of the file.
	Size int64
	// Renamed is the new name of the copy when another file had its name.
	// The receiver sends it in the error field of a TransferEnd that is ok,
	// which an older sender does not read.
	Renamed string
}

// Held reports that the receiver had the same bytes, so none were sent.
func (r Result) Held() bool { return r.Size > 0 && r.Offset == r.Size }

// LinkError is a read or write on the stream that failed: the link went
// down or the peer reset the stream. A transfer that fails with it can start
// again on a new stream, and goes on from the bytes the receiver kept.
type LinkError struct{ Err error }

func (e *LinkError) Error() string { return "the link failed during the transfer: " + e.Err.Error() }
func (e *LinkError) Unwrap() error { return e.Err }

// TransferError is a transfer that the peer refused or failed. Restarted means
// the receiver removed the bytes that it resumed from, because the whole file
// did not match the hash: a new transfer then starts at byte 0.
type TransferError struct {
	Msg       string
	Restarted bool
}

func (e *TransferError) Error() string { return e.Msg }

func peerFailed(what, text string) *TransferError {
	return &TransferError{Msg: what + invisible.OneLine(text)}
}

// Retry reports whether a transfer that failed with err can start again on
// a new stream.
func Retry(err error) bool {
	if _, ok := errors.AsType[*LinkError](err); ok {
		return true
	}
	pe, ok := errors.AsType[*TransferError](err)
	return ok && pe.Restarted
}

const restartedMark = " The bytes kept from the cut transfer were removed, so a new transfer starts at byte 0."

// SendFile sends the file at path on st, a transfer stream, as transfer id.
// target is the path the receiver writes, or empty for the receiver to pick.
//
// The offer carries a key, not the SHA-256 of the file, so the first byte
// goes out at once: the hash is computed beside the send and goes in the
// TransferEnd. The key names the bytes a receiver keeps from a cut transfer.
// A receiver whose target has the size of the file answers with the hash of
// the target; when it matches, no byte is sent. It returns when the receiver
// says it wrote the whole file and the hash matches.
func SendFile(ctx context.Context, st transport.Stream, id uint64, path, target string, progress Progress) (Result, error) {
	return sendFile(ctx, st, id, nil, path, target, progress)
}

// SendOpenFile sends a regular file opened inside a token's folder.
func SendOpenFile(ctx context.Context, st transport.Stream, id uint64, f *os.File) (Result, error) {
	return sendFile(ctx, st, id, f, f.Name(), "", nil)
}

func sendFile(ctx context.Context, st transport.Stream, id uint64, f *os.File, path, target string, progress Progress) (Result, error) {
	stop := context.AfterFunc(ctx, func() { st.Abort(0) })
	defer stop()
	res, err := sendOpen(ctx, st, id, f, path, target, progress)
	if err != nil {
		st.Abort(0)
	} else {
		_ = st.Close()
	}
	return res, err
}

func sendOpen(ctx context.Context, st transport.Stream, id uint64, f *os.File, path, target string, progress Progress) (Result, error) {
	scoped := f != nil
	if !scoped {
		var err error
		f, err = os.Open(path)
		if err != nil {
			return Result{}, err
		}
		defer func() { _ = f.Close() }()
	}
	info, err := f.Stat()
	if err != nil {
		return Result{}, err
	}
	if !info.Mode().IsRegular() {
		return Result{}, errfmt.Errorf("%s is not a regular file. TRP version 1 copies one file at a time", path)
	}
	if scoped && !ownedAlone(info) {
		return Result{}, errors.New("choose a regular file without hard links")
	}
	res := Result{Size: info.Size()}
	key, err := fileKey(f, info)
	if err != nil {
		return res, err
	}
	hctx, cancelHash := context.WithCancel(ctx)
	defer cancelHash()
	sum := hashFile(hctx, f, res.Size)
	w := frame.NewWriter(st)
	r := frame.NewReader(st)
	offer := msg.TransferOffer{Transfer: id, Name: filepath.Base(path), Size: uint64(res.Size), Mode: uint32(info.Mode().Perm()), MtimeUnixMS: info.ModTime().UnixMilli(), Key: key, Path: target}
	if err := w.WriteFrame(frame.TypeTransferOffer, offer.AppendProto(nil)); err != nil {
		return res, stopReason(st, r, err)
	}
	var accept msg.TransferAccept
	if err := next(r, frame.TypeTransferAccept, &accept); err != nil {
		return res, err
	}
	if accept.Refuse {
		return res, peerFailed("", accept.Reason)
	}
	if accept.Offset > uint64(res.Size) {
		return res, &TransferError{Msg: errfmt.Errorf("the receiver asked for byte %d of a file of %d bytes", accept.Offset, res.Size).Error()}
	}
	res.Offset = int64(accept.Offset)
	if len(accept.Hash) == sha256.Size && res.Offset == res.Size {
		got, err := sum(ctx)
		if err != nil {
			return res, err
		}
		if !bytes.Equal(got, accept.Hash) {
			res.Offset = 0
		}
	}
	if progress != nil {
		progress(res.Offset, res.Size)
	}
	buf := make([]byte, ChunkSize)
	at := res.Offset
	for at < res.Size {
		n, err := f.ReadAt(buf[:min(int64(len(buf)), res.Size-at)], at)
		if n > 0 {
			c := msg.TransferChunk{Transfer: id, Offset: uint64(at), Data: buf[:n]}
			if werr := w.WriteFrame(frame.TypeTransferChunk, c.AppendProto(nil)); werr != nil {
				return res, stopReason(st, r, werr)
			}
			at += int64(n)
			if progress != nil {
				progress(at, res.Size)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return res, errfmt.Errorf("%s got shorter while it was sent", path)
			}
			return res, err
		}
	}
	got, err := sum(ctx)
	if err != nil {
		return res, err
	}
	end := msg.TransferEnd{Transfer: id, Hash: got, Ok: true}
	if err := w.WriteFrame(frame.TypeTransferEnd, end.AppendProto(nil)); err != nil {
		return res, &LinkError{err}
	}
	var done msg.TransferEnd
	if err := next(r, frame.TypeTransferEnd, &done); err != nil {
		return res, err
	}
	if done.Ok {
		res.Renamed = done.Error
	} else {
		e := peerFailed("", done.Error)
		if res.Offset > 0 && strings.HasSuffix(done.Error, restartedMark) {
			e.Restarted = true
		}
		return res, e
	}
	return res, nil
}

const reasonWait = 5 * time.Second

func stopReason(st transport.Stream, r *frame.Reader, werr error) error {
	_ = st.SetReadDeadline(time.Now().Add(reasonWait))
	var end msg.TransferEnd
	err := next(r, frame.TypeTransferEnd, &end)
	if err == nil && !end.Ok && end.Error != "" {
		return peerFailed("", end.Error)
	}
	if te, ok := errors.AsType[*TransferError](err); ok {
		return te
	}
	return &LinkError{werr}
}

func hashFile(ctx context.Context, f *os.File, size int64) func(context.Context) ([]byte, error) {
	done := make(chan struct{})
	var sum []byte
	var err error
	go func() {
		defer close(done)
		h := sha256.New()
		if _, err = io.Copy(h, io.NewSectionReader(f, 0, size)); err == nil {
			err = ctx.Err()
		}
		sum = h.Sum(nil)
	}()
	return func(wait context.Context) ([]byte, error) {
		select {
		case <-done:
			return sum, err
		case <-wait.Done():
			return nil, wait.Err()
		}
	}
}

const keyEdge = 1 << 20

// KeyOf is the key SendFile puts in the offer of the file at path. The
// receiver names the bytes it keeps from a cut transfer by the first 8 bytes
// of it.
func KeyOf(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return fileKey(f, info)
}

func fileKey(f *os.File, info fs.FileInfo) ([]byte, error) {
	h := sha256.New()
	var meta [16]byte
	binary.LittleEndian.PutUint64(meta[:8], uint64(info.Size()))
	binary.LittleEndian.PutUint64(meta[8:], uint64(info.ModTime().UnixNano()))
	h.Write([]byte("tuios-trp-key-1"))
	h.Write(meta[:])
	size := info.Size()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, min(size, keyEdge))); err != nil {
		return nil, err
	}
	if size > keyEdge {
		if _, err := io.Copy(h, io.NewSectionReader(f, max(keyEdge, size-keyEdge), min(keyEdge, size-keyEdge))); err != nil {
			return nil, err
		}
	}
	return h.Sum(nil), nil
}

// Resolve picks the path a receiver writes for an offer, or refuses it.
type Resolve func(offer *msg.TransferOffer) (string, error)

// ReceiveFile takes one file from st, a transfer stream, and writes it where
// resolve says. It writes a file beside the target and renames it only when
// the hash of the bytes matches the hash of the sender.
//
// When the offer carries the hash of the file, the file beside the target is
// named by that hash and stays when the link fails. A later offer of the
// same file goes on from the bytes in it. A target that holds the same bytes
// is not written again.
//
// A transfer that starts again after a lost link can come on a new stream
// while the receive on the old stream has not seen the loss yet. The new
// receive ends the old one, and waits up to 10 seconds for it to let go of
// the file. After its last TransferEnd, a receiver waits for the sender to
// close its side, so a process that ends right after it does not cut that
// frame off.
func ReceiveFile(ctx context.Context, st transport.Stream, resolve Resolve, progress Progress) (Result, error) {
	return ReceiveWithCommit(ctx, st, resolve, progress, nil)
}

// ReceiveWithCommit lets the receiver install a verified file before acknowledging it.
func ReceiveWithCommit(ctx context.Context, st transport.Stream, resolve Resolve, progress Progress, commit func(string, string) error) (Result, error) {
	res, err := receiveFile(ctx, st, resolve, progress, commit)
	if err != nil {
		_ = st.Close()
	}
	return res, err
}

func receiveFile(ctx context.Context, st transport.Stream, resolve Resolve, progress Progress, commit func(string, string) error) (Result, error) {
	stop := context.AfterFunc(ctx, func() { st.Abort(0) })
	defer stop()
	w := frame.NewWriter(st)
	r := frame.NewReader(st)
	var offer msg.TransferOffer
	if err := next(r, frame.TypeTransferOffer, &offer); err != nil {
		return Result{}, err
	}
	res := Result{Size: int64(offer.Size)}
	refuse := func(err error) (Result, error) {
		a := msg.TransferAccept{Transfer: offer.Transfer, Refuse: true, Reason: err.Error()}
		_ = w.WriteFrame(frame.TypeTransferAccept, a.AppendProto(nil))
		return res, err
	}
	target, err := resolve(&offer)
	if err != nil {
		return refuse(err)
	}
	res.Path = target
	if len(offer.Hash) != 0 && len(offer.Hash) != sha256.Size {
		return refuse(errors.New("the hash of the offer is not a SHA-256"))
	}
	if len(offer.Key) != 0 && len(offer.Key) != sha256.Size {
		return refuse(errors.New("the key of the offer is not 32 bytes"))
	}
	if len(offer.Hash) == sha256.Size && sameFile(target, &offer) {
		return receiveHeld(w, r, st, &offer, res)
	}
	name := offer.Hash
	if len(name) == 0 {
		name = offer.Key
	}
	part, release, err := openPart(ctx, target, name, offer.Size, func() { st.Abort(0) })
	if err != nil {
		return refuse(err)
	}
	defer release()
	keep := false
	finished := false
	defer func() {
		_ = part.f.Close()
		if !finished && !keep {
			_ = os.Remove(part.f.Name())
		}
	}()
	res.Offset = part.size
	a := msg.TransferAccept{Transfer: offer.Transfer, Offset: uint64(part.size)}
	var held []byte
	if len(offer.Hash) == 0 && len(offer.Key) == sha256.Size && part.size == 0 {
		if sum, ok := targetSum(target, int64(offer.Size)); ok {
			held = sum
			a.Offset, a.Hash = offer.Size, sum
		}
	}
	if err := w.WriteFrame(frame.TypeTransferAccept, a.AppendProto(nil)); err != nil {
		keep = part.kept
		return res, &LinkError{err}
	}
	var first *frame.Frame
	if held != nil {
		f, err := r.Next()
		if err != nil {
			return res, &LinkError{err}
		}
		if f.Type == frame.TypeTransferEnd {
			var end msg.TransferEnd
			if err := end.Unmarshal(f.Body); err != nil {
				return res, err
			}
			return heldEnd(w, r, st, &offer, &end, held, res)
		}
		first = &f
	}
	h := part.hash
	at := uint64(part.size)
	if progress != nil {
		progress(int64(at), res.Size)
	}
	var end msg.TransferEnd
	for {
		var f frame.Frame
		if first != nil {
			f, first = *first, nil
		} else if f, err = r.Next(); err != nil {
			keep = part.kept
			return res, &LinkError{err}
		}
		if f.Type == frame.TypeTransferEnd {
			if err := end.Unmarshal(f.Body); err != nil {
				return res, err
			}
			break
		}
		if f.Type == frame.TypeError {
			keep = part.kept
			var e msg.Error
			if e.Unmarshal(f.Body) == nil {
				return res, peerFailed("", e.Message)
			}
			return res, &LinkError{errors.New("the peer ended the stream")}
		}
		if f.Type != frame.TypeTransferChunk {
			continue
		}
		var c msg.TransferChunk
		if err := c.UnmarshalAlias(f.Body); err != nil {
			return res, err
		}
		if c.Offset != at {
			return res, fail(w, offer.Transfer, errfmt.Errorf("a chunk starts at byte %d, but %d bytes came before it", c.Offset, at))
		}
		if at+uint64(len(c.Data)) > offer.Size {
			return res, fail(w, offer.Transfer, errfmt.Errorf("the sender sent more than the %d bytes of its offer", offer.Size))
		}
		if _, err := part.f.Write(c.Data); err != nil {
			return res, fail(w, offer.Transfer, err)
		}
		h.Write(c.Data)
		at += uint64(len(c.Data))
		if progress != nil {
			progress(int64(at), res.Size)
		}
	}
	sum := h.Sum(nil)
	switch {
	case !end.Ok:
		return res, peerFailed("the sender stopped the transfer: ", end.Error)
	case at != offer.Size:
		return res, fail(w, offer.Transfer, errfmt.Errorf("got %d bytes of %d", at, offer.Size))
	case !bytes.Equal(sum, end.Hash) || (len(offer.Hash) != 0 && !bytes.Equal(sum, offer.Hash)):
		why := "the SHA-256 of the bytes does not match the hash of the sender."
		if part.size > 0 {
			why += restartedMark
		}
		return res, fail(w, offer.Transfer, errors.New(why))
	}
	if offer.Mode != 0 {
		_ = part.f.Chmod(fs.FileMode(offer.Mode).Perm() &^ (fs.FileMode(processUmask) | 0o022))
	}
	if err := part.f.Close(); err != nil {
		return res, fail(w, offer.Transfer, err)
	}
	if err := part.stillOurs(); err != nil {
		return res, fail(w, offer.Transfer, err)
	}
	if offer.MtimeUnixMS != 0 {
		mt := time.UnixMilli(offer.MtimeUnixMS)
		_ = os.Chtimes(part.f.Name(), mt, mt)
	}
	if commit == nil {
		res.Path, err = publishCopy(part.f.Name(), target)
	} else {
		err = commit(part.f.Name(), target)
	}
	if err != nil {
		return res, fail(w, offer.Transfer, err)
	}
	finished = true
	done := msg.TransferEnd{Transfer: offer.Transfer, Hash: sum, Ok: true}
	if commit == nil && res.Path != target {
		res.Renamed = filepath.Base(res.Path)
		done.Error = res.Renamed
	}
	if err := w.WriteFrame(frame.TypeTransferEnd, done.AppendProto(nil)); err != nil {
		return res, &LinkError{err}
	}
	_ = st.CloseWrite()
	waitPeerClose(r, st)
	return res, nil
}

func publishCopy(part, target string) (string, error) {
	ext := filepath.Ext(target)
	stem := strings.TrimSuffix(target, ext)
	for i := 1; i <= 10000; i++ {
		path := target
		if i > 1 {
			path = stem + " (" + strconv.Itoa(i) + ")" + ext
		}
		err := os.Link(part, path)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return path, os.Remove(part)
	}
	return "", errors.New("too many files have this name. Choose another name")
}

const endWait = 5 * time.Second

func waitPeerClose(r *frame.Reader, st transport.Stream) {
	t := time.AfterFunc(endWait, func() { st.Abort(0) })
	defer t.Stop()
	for {
		if _, err := r.Next(); err != nil {
			return
		}
	}
}

func receiveHeld(w *frame.Writer, r *frame.Reader, st transport.Stream, offer *msg.TransferOffer, res Result) (Result, error) {
	res.Offset = res.Size
	a := msg.TransferAccept{Transfer: offer.Transfer, Offset: offer.Size}
	if err := w.WriteFrame(frame.TypeTransferAccept, a.AppendProto(nil)); err != nil {
		return res, &LinkError{err}
	}
	var end msg.TransferEnd
	if err := next(r, frame.TypeTransferEnd, &end); err != nil {
		return res, err
	}
	if !end.Ok {
		return res, peerFailed("the sender stopped the transfer: ", end.Error)
	}
	if !bytes.Equal(end.Hash, offer.Hash) {
		return res, fail(w, offer.Transfer, errors.New("the hash at the end of the transfer differs from the hash of the offer"))
	}
	done := msg.TransferEnd{Transfer: offer.Transfer, Hash: offer.Hash, Ok: true}
	if err := w.WriteFrame(frame.TypeTransferEnd, done.AppendProto(nil)); err != nil {
		return res, &LinkError{err}
	}
	_ = st.CloseWrite()
	waitPeerClose(r, st)
	return res, nil
}

func heldEnd(w *frame.Writer, r *frame.Reader, st transport.Stream, offer *msg.TransferOffer, end *msg.TransferEnd, sum []byte, res Result) (Result, error) {
	res.Offset = res.Size
	if !end.Ok {
		return res, peerFailed("the sender stopped the transfer: ", end.Error)
	}
	if !bytes.Equal(end.Hash, sum) {
		return res, fail(w, offer.Transfer, errors.New("the hash at the end of the transfer differs from the hash of the target"))
	}
	done := msg.TransferEnd{Transfer: offer.Transfer, Hash: sum, Ok: true}
	if err := w.WriteFrame(frame.TypeTransferEnd, done.AppendProto(nil)); err != nil {
		return res, &LinkError{err}
	}
	_ = st.CloseWrite()
	waitPeerClose(r, st)
	return res, nil
}

func targetSum(target string, size int64) ([]byte, bool) {
	f, err := os.Open(target)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return nil, false
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, false
	}
	return h.Sum(nil), true
}

func sameFile(target string, offer *msg.TransferOffer) bool {
	f, err := os.Open(target)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(offer.Size) {
		return false
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return bytes.Equal(h.Sum(nil), offer.Hash)
}

type part struct {
	f    *os.File
	info fs.FileInfo
	size int64
	hash hash.Hash
	kept bool
}

var errNotPart = errors.New("the part file is not a regular file of this user")

func findKept(prefix string) (*os.File, fs.FileInfo) {
	dir, base := filepath.Dir(prefix), filepath.Base(prefix)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, base) || !strings.HasSuffix(n, ".part") {
			continue
		}
		if f, info, err := openKept(filepath.Join(dir, n)); err == nil {
			return f, info
		}
	}
	return nil, nil
}

func openKept(path string) (*os.File, fs.FileInfo, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() || !ownedAlone(before) {
		return nil, nil, errNotPart
	}
	f, err := os.OpenFile(path, os.O_RDWR|noFollow, 0)
	if err != nil {
		return nil, nil, err
	}
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) || !ownedAlone(after) {
		_ = f.Close()
		return nil, nil, errNotPart
	}
	return f, after, nil
}

func newPart(prefix string) (*os.File, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	return os.OpenFile(prefix+"."+hex.EncodeToString(b[:])+".part", os.O_CREATE|os.O_EXCL|os.O_RDWR|noFollow, 0o600)
}

func (p *part) stillOurs() error {
	now, err := os.Lstat(p.f.Name())
	if err != nil {
		return err
	}
	if !now.Mode().IsRegular() || !os.SameFile(now, p.info) {
		return errNotPart
	}
	return nil
}

func partPrefix(target string, hash []byte) string {
	return filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".tuios-trp-"+hex.EncodeToString(hash[:8]))
}

func openPart(ctx context.Context, target string, name []byte, size uint64, abort func()) (*part, func(), error) {
	if len(name) != sha256.Size {
		f, err := tempBeside(target)
		if err != nil {
			return nil, nil, err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, nil, err
		}
		return &part{f: f, info: info, hash: sha256.New()}, func() {}, nil
	}
	prefix := partPrefix(target, name)
	release, err := claim(ctx, prefix, abort)
	if err != nil {
		return nil, nil, err
	}
	p := &part{hash: sha256.New(), kept: true}
	f, info := findKept(prefix)
	if f == nil {
		if f, err = newPart(prefix); err == nil {
			info, err = f.Stat()
		}
		if err != nil {
			if f != nil {
				_ = f.Close()
			}
			release()
			return nil, nil, err
		}
	}
	p.f, p.info = f, info
	if info.Size() <= int64(size) {
		n, cerr := io.Copy(p.hash, f)
		if cerr == nil {
			p.size = n
		}
	}
	if p.size == 0 {
		p.hash = sha256.New()
		if err := f.Truncate(0); err != nil {
			_ = f.Close()
			release()
			return nil, nil, err
		}
	}
	if _, err := f.Seek(p.size, io.SeekStart); err != nil {
		_ = f.Close()
		release()
		return nil, nil, err
	}
	return p, release, nil
}

var claims struct {
	sync.Mutex
	held map[string]*claimed
}

type claimed struct {
	abort func()
	done  chan struct{}
}

const abortGrace = 10 * time.Second

func claim(ctx context.Context, name string, abort func()) (func(), error) {
	for {
		claims.Lock()
		if claims.held == nil {
			claims.held = map[string]*claimed{}
		}
		old := claims.held[name]
		if old == nil {
			c := &claimed{abort: abort, done: make(chan struct{})}
			claims.held[name] = c
			claims.Unlock()
			return func() {
				claims.Lock()
				if claims.held[name] == c {
					delete(claims.held, name)
				}
				claims.Unlock()
				close(c.done)
			}, nil
		}
		claims.Unlock()
		old.abort()
		select {
		case <-old.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(abortGrace):
			return nil, errors.New("another transfer of the same file did not stop")
		}
	}
}

func fail(w *frame.Writer, id uint64, err error) error {
	end := msg.TransferEnd{Transfer: id, Error: err.Error()}
	_ = w.WriteFrame(frame.TypeTransferEnd, end.AppendProto(nil))
	return err
}

func tempBeside(target string) (*os.File, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	name := filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".tuios-trp-"+hex.EncodeToString(b[:]))
	return os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
}

type unmarshaler interface{ Unmarshal([]byte) error }

func next(r *frame.Reader, t frame.Type, m unmarshaler) error {
	for {
		f, err := r.Next()
		if err != nil {
			return &LinkError{err}
		}
		switch f.Type {
		case t:
			return m.Unmarshal(f.Body)
		case frame.TypeError:
			var e msg.Error
			if e.Unmarshal(f.Body) == nil {
				return peerFailed("", e.Message)
			}
			return &LinkError{errors.New("the peer ended the stream")}
		}
	}
}

// TargetPath is where a receiver writes an offer: path when it names a file
// or a directory to hold the file, and name in dir when path is empty.
func TargetPath(path, name, dir string) (string, error) {
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return "", errors.New("the offer has no valid file name")
	}
	if path == "" {
		return filepath.Join(dir, name), nil
	}
	needsDir := os.IsPathSeparator(path[len(path)-1])
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return filepath.Join(path, name), nil
	}
	if needsDir {
		return "", targetFolderError(path, err)
	}
	parent := filepath.Dir(path)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return "", targetFolderError(parent, err)
	}
	return path, nil
}

func targetFolderError(path string, err error) error {
	switch {
	case err == nil:
		return errfmt.Errorf("%s is a file. Choose a folder for the copy", path)
	case errors.Is(err, fs.ErrNotExist):
		return errfmt.Errorf("the folder %s does not exist. Create it before you copy the file", path)
	default:
		return errfmt.Errorf("cannot open the folder %s. Check the path and permissions: %w", path, err)
	}
}
