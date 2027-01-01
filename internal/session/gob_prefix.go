package session

import (
	"bytes"
	"encoding/gob"
	"errors"
	"io"
	"reflect"
	"sync"
	"sync/atomic"
)

type gobPrefix struct {
	mu       sync.Mutex
	defs     []byte
	first    []byte
	valueID  int
	elem     reflect.Type
	encInit  bool
	encOK    bool
	broken   bool
	enc      *gob.Encoder
	encBuf   bytes.Buffer
	dec      *gob.Decoder
	decIn    gobInput
	peers    [gobPeerMax]*gobPeer
	peerNext int
	bounded  bool
}

type gobPeer struct {
	defs    []byte
	valueID int
	bounded bool
	dec     *gob.Decoder
	in      gobInput
}

const gobPeerMax = 4

var (
	gobPrefixes    sync.Map
	gobPrefixKinds atomic.Int32
)

const gobPrefixMaxTypes = 128

func gobPrefixForDecode(t reflect.Type) *gobPrefix {
	if p, ok := gobPrefixes.Load(t); ok {
		gp, _ := p.(*gobPrefix)
		return gp
	}
	if gobPrefixKinds.Add(1) > gobPrefixMaxTypes {
		gobPrefixKinds.Add(-1)
		return nil
	}
	gp := newGobPrefix(t)
	p, loaded := gobPrefixes.LoadOrStore(t, gp)
	if loaded {
		gobPrefixKinds.Add(-1)
	}
	got, _ := p.(*gobPrefix)
	return got
}

func gobPrefixFor(t reflect.Type) *gobPrefix {
	gp := gobPrefixForDecode(t)
	if gp == nil || !gp.ensureEnc() {
		return nil
	}
	return gp
}

func newGobPrefix(t reflect.Type) *gobPrefix {
	if t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct || holdsInterface(t.Elem(), map[reflect.Type]bool{}) {
		return nil
	}
	return &gobPrefix{elem: t.Elem()}
}

func (gp *gobPrefix) ensureEnc() bool {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	if gp.encInit {
		return gp.encOK
	}
	gp.encInit = true
	enc := gob.NewEncoder(&gp.encBuf)
	zero := reflect.New(gp.elem).Interface()
	if err := enc.Encode(zero); err == nil {
		first := bytes.Clone(gp.encBuf.Bytes())
		gp.encBuf.Reset()
		if err := enc.Encode(zero); err == nil {
			value := gp.encBuf.Bytes()
			if id, ok := gobMessageTypeID(value); ok && id > 0 && len(value) < len(first) && bytes.HasSuffix(first, value) {
				gp.enc = enc
				gp.defs = first[:len(first)-len(value)]
				gp.first, gp.valueID = first, id
				gp.bounded = gobBounded(first)
				gp.encBuf.Reset()
				gp.encOK = true
				return true
			}
		}
	}
	gp.encBuf = bytes.Buffer{}
	return false
}

func (gp *gobPrefix) resetDecoder() error {
	gp.dec = gob.NewDecoder(&gp.decIn)
	gp.decIn.b = gp.first
	err := gp.dec.Decode(reflect.New(gp.elem).Interface())
	if err == nil && len(gp.decIn.b) != 0 {
		err = errors.New("gob payload has bytes after its value")
	}
	gp.decIn.b = nil
	return err
}

func gobMessageTypeID(b []byte) (int, bool) {
	s := &gobScan{data: b, lim: len(b)}
	if _, err := s.uint(); err != nil {
		return 0, false
	}
	u, err := s.uint()
	if err != nil {
		return 0, false
	}
	if u&1 != 0 {
		return int(^(u >> 1)), true
	}
	return int(u >> 1), true
}

func (gp *gobPrefix) encode(v any) ([]byte, error) {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	gp.encBuf.Reset()
	if err := gp.enc.Encode(v); err != nil {
		if _, kept := gobPrefixes.LoadAndDelete(reflect.TypeOf(v)); kept {
			gobPrefixKinds.Add(-1)
		}
		return nil, err
	}
	out := make([]byte, 0, len(gp.defs)+gp.encBuf.Len())
	out = append(out, gp.defs...)
	out = append(out, gp.encBuf.Bytes()...)
	if gp.encBuf.Cap() > gobKeepMax {
		gp.encBuf = bytes.Buffer{}
	}
	return out, nil
}

const gobKeepMax = 64 << 10

var errGobPrefixMiss = errors.New("gob payload does not start with the kept definitions")

func (gp *gobPrefix) decode(data []byte, v any) error {
	if len(data) > gobKeepMax {
		return errGobPrefixMiss
	}
	gp.mu.Lock()
	encOK := gp.encOK
	defs := gp.defs
	valueID := gp.valueID
	broken := gp.broken
	gp.mu.Unlock()
	if !encOK || !bytes.HasPrefix(data, defs) {
		return gp.decodePeer(data, v)
	}
	if broken {
		return errGobPrefixMiss
	}
	if id, ok := gobMessageTypeID(data[len(defs):]); !ok || id != valueID {
		return errGobPrefixMiss
	}
	gp.mu.Lock()
	defer gp.mu.Unlock()
	if gp.broken {
		return errGobPrefixMiss
	}
	if gp.dec == nil {
		if err := gp.resetDecoder(); err != nil {
			gp.broken = true
			return errGobPrefixMiss
		}
	}
	gp.decIn.b = data[len(defs):]
	err := gp.dec.Decode(v)
	if err == nil && len(gp.decIn.b) != 0 {
		err = errors.New("gob payload has bytes after its value")
	}
	gp.decIn.b = nil
	if err != nil {
		gp.broken = gp.resetDecoder() != nil
	}
	return err
}

func (gp *gobPrefix) decodePeer(data []byte, v any) error {
	n, id, ok := gobSplitDefs(data)
	if !ok || n == 0 {
		return errGobPrefixMiss
	}
	defs := data[:n]
	gp.mu.Lock()
	defer gp.mu.Unlock()
	for i, p := range gp.peers {
		if p == nil || p.valueID != id || !bytes.Equal(p.defs, defs) {
			continue
		}
		p.in.b = data[n:]
		err := p.dec.Decode(v)
		if err == nil && len(p.in.b) != 0 {
			err = errors.New("gob payload has bytes after its value")
		}
		p.in.b = nil
		if err != nil {
			gp.peers[i] = nil
		}
		return err
	}
	p := &gobPeer{defs: bytes.Clone(defs), valueID: id, bounded: gobBounded(data)}
	p.dec = gob.NewDecoder(&p.in)
	p.in.b = data
	err := p.dec.Decode(v)
	if err == nil && len(p.in.b) != 0 {
		err = errors.New("gob payload has bytes after its value")
	}
	p.in.b = nil
	if err != nil {
		return err
	}
	gp.peers[gp.peerNext] = p
	gp.peerNext = (gp.peerNext + 1) % gobPeerMax
	return nil
}

func gobBounded(data []byte) bool {
	s := &gobScan{data: data}
	id, err := s.typeSequence(false)
	return err == nil && s.boundedByType(id)
}

func (gp *gobPrefix) boundedDefs(data []byte) bool {
	if len(data) > gobKeepMax {
		return false
	}
	n, id, ok := gobSplitDefs(data)
	if !ok {
		return false
	}
	defs := data[:n]
	gp.mu.Lock()
	defer gp.mu.Unlock()
	if id == gp.valueID && bytes.Equal(defs, gp.defs) {
		return gp.bounded
	}
	for _, p := range gp.peers {
		if p != nil && p.valueID == id && bytes.Equal(p.defs, defs) {
			return p.bounded
		}
	}
	return false
}

func gobSplitDefs(b []byte) (int, int, bool) {
	pos := 0
	for pos < len(b) {
		s := &gobScan{data: b[pos:], lim: len(b) - pos}
		size, err := s.uint()
		if err != nil || size > uint64(len(b)-pos-s.pos) {
			return 0, 0, false
		}
		id, ok := gobMessageTypeID(b[pos:])
		if !ok {
			return 0, 0, false
		}
		end := pos + s.pos + int(size)
		if id > 0 {
			return pos, id, end == len(b)
		}
		pos = end
	}
	return 0, 0, false
}

type gobInput struct{ b []byte }

func (in *gobInput) Read(p []byte) (int, error) {
	if len(in.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, in.b)
	in.b = in.b[n:]
	return n, nil
}

func (in *gobInput) ReadByte() (byte, error) {
	if len(in.b) == 0 {
		return 0, io.EOF
	}
	c := in.b[0]
	in.b = in.b[1:]
	return c, nil
}

func holdsInterface(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	if t.Implements(gobOpaqueType) || reflect.PointerTo(t).Implements(gobOpaqueType) {
		return false
	}
	switch t.Kind() {
	case reflect.Interface:
		return true
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return holdsInterface(t.Elem(), seen)
	case reflect.Map:
		return holdsInterface(t.Key(), seen) || holdsInterface(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			if holdsInterface(f.Type, seen) {
				return true
			}
		}
	}
	return false
}

var gobOpaqueType = reflect.TypeFor[gob.GobEncoder]()
