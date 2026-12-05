package trplink

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/transport"
)

// ChunkSize is the most file bytes one TransferChunk frame carries.
const ChunkSize = 256 << 10

// Progress gets the bytes done so far and the size of the file.
type Progress func(done, size int64)

// SendFile sends the file at path on st, a transfer stream, as transfer id.
// target is the path the receiver writes, or empty for the receiver to pick.
// It returns when the receiver says it wrote the whole file and the hash
// matches.
func SendFile(ctx context.Context, st transport.Stream, id uint64, path, target string, progress Progress) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errfmt.Errorf("%s is not a regular file. TRP version 1 copies one file at a time", path)
	}
	stop := context.AfterFunc(ctx, func() { st.Abort(0) })
	defer stop()
	w := frame.NewWriter(st)
	r := frame.NewReader(st)
	offer := msg.TransferOffer{Transfer: id, Name: filepath.Base(path), Size: uint64(info.Size()), Mode: uint32(info.Mode().Perm()), MtimeUnixMS: info.ModTime().UnixMilli(), Path: target}
	if err := w.WriteFrame(frame.TypeTransferOffer, offer.AppendProto(nil)); err != nil {
		return err
	}
	var accept msg.TransferAccept
	if err := next(r, frame.TypeTransferAccept, &accept); err != nil {
		return err
	}
	if accept.Refuse {
		return errors.New(accept.Reason)
	}
	h := sha256.New()
	buf := make([]byte, ChunkSize)
	var at int64
	for {
		n, err := io.ReadFull(f, buf)
		if n > 0 {
			h.Write(buf[:n])
			c := msg.TransferChunk{Transfer: id, Offset: uint64(at), Data: buf[:n]}
			if werr := w.WriteFrame(frame.TypeTransferChunk, c.AppendProto(nil)); werr != nil {
				return werr
			}
			at += int64(n)
			if progress != nil {
				progress(at, info.Size())
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	end := msg.TransferEnd{Transfer: id, Hash: h.Sum(nil), Ok: true}
	if err := w.WriteFrame(frame.TypeTransferEnd, end.AppendProto(nil)); err != nil {
		return err
	}
	var done msg.TransferEnd
	if err := next(r, frame.TypeTransferEnd, &done); err != nil {
		return err
	}
	if !done.Ok {
		return errors.New(done.Error)
	}
	_ = st.CloseWrite()
	return nil
}

// Resolve picks the path a receiver writes for an offer, or refuses it.
type Resolve func(offer *msg.TransferOffer) (string, error)

// ReceiveFile takes one file from st, a transfer stream, and writes it where
// resolve says. It writes a temporary file beside the target and renames it
// only when the hash of the bytes matches the hash of the sender.
func ReceiveFile(ctx context.Context, st transport.Stream, resolve Resolve, progress Progress) (string, error) {
	stop := context.AfterFunc(ctx, func() { st.Abort(0) })
	defer stop()
	w := frame.NewWriter(st)
	r := frame.NewReader(st)
	var offer msg.TransferOffer
	if err := next(r, frame.TypeTransferOffer, &offer); err != nil {
		return "", err
	}
	target, err := resolve(&offer)
	if err != nil {
		a := msg.TransferAccept{Transfer: offer.Transfer, Refuse: true, Reason: err.Error()}
		_ = w.WriteFrame(frame.TypeTransferAccept, a.AppendProto(nil))
		_ = st.Close()
		return "", err
	}
	tmp, err := tempBeside(target)
	if err != nil {
		a := msg.TransferAccept{Transfer: offer.Transfer, Refuse: true, Reason: err.Error()}
		_ = w.WriteFrame(frame.TypeTransferAccept, a.AppendProto(nil))
		_ = st.Close()
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	a := msg.TransferAccept{Transfer: offer.Transfer}
	if err := w.WriteFrame(frame.TypeTransferAccept, a.AppendProto(nil)); err != nil {
		return "", err
	}
	h := sha256.New()
	var at uint64
	var end msg.TransferEnd
	for {
		f, err := r.Next()
		if err != nil {
			return "", err
		}
		if f.Type == frame.TypeTransferEnd {
			if err := end.Unmarshal(f.Body); err != nil {
				return "", err
			}
			break
		}
		if f.Type != frame.TypeTransferChunk {
			continue
		}
		var c msg.TransferChunk
		if err := c.UnmarshalAlias(f.Body); err != nil {
			return "", err
		}
		if c.Offset != at {
			return "", errfmt.Errorf("a chunk starts at byte %d, but %d bytes came before it", c.Offset, at)
		}
		if _, err := tmp.Write(c.Data); err != nil {
			return "", fail(w, offer.Transfer, err)
		}
		h.Write(c.Data)
		at += uint64(len(c.Data))
		if progress != nil {
			progress(int64(at), int64(offer.Size))
		}
	}
	sum := h.Sum(nil)
	switch {
	case !end.Ok:
		return "", errors.New("the sender stopped the transfer: " + end.Error)
	case at != offer.Size:
		return "", fail(w, offer.Transfer, errfmt.Errorf("got %d bytes of %d", at, offer.Size))
	case hex.EncodeToString(sum) != hex.EncodeToString(end.Hash):
		return "", fail(w, offer.Transfer, errors.New("the SHA-256 of the bytes does not match the hash of the sender"))
	}
	if err := tmp.Close(); err != nil {
		return "", fail(w, offer.Transfer, err)
	}
	if offer.Mode != 0 {
		_ = os.Chmod(tmp.Name(), fs.FileMode(offer.Mode).Perm())
	}
	if offer.MtimeUnixMS != 0 {
		mt := time.UnixMilli(offer.MtimeUnixMS)
		_ = os.Chtimes(tmp.Name(), mt, mt)
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return "", fail(w, offer.Transfer, err)
	}
	ok = true
	done := msg.TransferEnd{Transfer: offer.Transfer, Hash: sum, Ok: true}
	if err := w.WriteFrame(frame.TypeTransferEnd, done.AppendProto(nil)); err != nil {
		return target, err
	}
	_ = st.CloseWrite()
	return target, nil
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
			return err
		}
		switch f.Type {
		case t:
			return m.Unmarshal(f.Body)
		case frame.TypeError:
			var e msg.Error
			if e.Unmarshal(f.Body) == nil {
				return errors.New(e.Message)
			}
			return errors.New("the peer ended the stream")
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
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return filepath.Join(path, name), nil
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return "", errfmt.Errorf("the folder %s does not exist", filepath.Dir(path))
	}
	return path, nil
}
