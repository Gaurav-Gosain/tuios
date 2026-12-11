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
	mu      sync.Mutex
	defs    []byte
	first   []byte
	valueID int
	elem    reflect.Type
	broken  bool
	enc     *gob.Encoder
	encBuf  bytes.Buffer
	dec     *gob.Decoder
	decIn   gobInput
}

var (
	gobPrefixes    sync.Map
	gobPrefixKinds atomic.Int32
)

const gobPrefixMaxTypes = 128

func gobPrefixFor(t reflect.Type) *gobPrefix {
	if p, ok := gobPrefixes.Load(t); ok {
		gp, _ := p.(*gobPrefix)
		return gp
	}
	if gobPrefixKinds.Add(1) > gobPrefixMaxTypes {
		gobPrefixKinds.Add(-1)
		return nil
	}
	gp := newGobPrefix(t)
	p, _ := gobPrefixes.LoadOrStore(t, gp)
	got, _ := p.(*gobPrefix)
	return got
}

func newGobPrefix(t reflect.Type) *gobPrefix {
	if t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct || holdsInterface(t.Elem(), map[reflect.Type]bool{}) {
		return nil
	}
	gp := &gobPrefix{}
	gp.enc = gob.NewEncoder(&gp.encBuf)
	zero := reflect.New(t.Elem()).Interface()
	if err := gp.enc.Encode(zero); err != nil {
		return nil
	}
	first := bytes.Clone(gp.encBuf.Bytes())
	gp.encBuf.Reset()
	if err := gp.enc.Encode(zero); err != nil {
		return nil
	}
	value := gp.encBuf.Bytes()
	if len(value) >= len(first) || !bytes.HasSuffix(first, value) {
		return nil
	}
	id, ok := gobMessageTypeID(value)
	if !ok || id <= 0 {
		return nil
	}
	gp.defs = first[:len(first)-len(value)]
	gp.first, gp.valueID, gp.elem = first, id, t.Elem()
	gp.encBuf.Reset()
	if gp.resetDecoder() != nil {
		return nil
	}
	return gp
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
		gobPrefixes.Delete(reflect.TypeOf(v))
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
	if len(data) > gobKeepMax || !bytes.HasPrefix(data, gp.defs) {
		return errGobPrefixMiss
	}
	gp.mu.Lock()
	broken := gp.broken
	gp.mu.Unlock()
	if broken {
		return errGobPrefixMiss
	}
	if id, ok := gobMessageTypeID(data[len(gp.defs):]); !ok || id != gp.valueID {
		return errGobPrefixMiss
	}
	gp.mu.Lock()
	defer gp.mu.Unlock()
	gp.decIn.b = data[len(gp.defs):]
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
