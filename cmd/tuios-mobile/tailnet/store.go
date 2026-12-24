package tailnet

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"tailscale.com/ipn"
)

const (
	keySize   = 32
	stateFile = "state.sealed"
	joinedKey = ipn.StateKey("tuios-joined")
	nameKey   = ipn.StateKey("tuios-name")
)

var sealedFor = []byte("tuios-tailnet-v1")

type sealed struct {
	path string
	aead cipher.AEAD

	mu    sync.Mutex
	state map[ipn.StateKey][]byte
}

func openStore(dir string, key []byte) (*sealed, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("the key of the tailnet state has %d bytes, not %d", len(key), keySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	s := &sealed{path: filepath.Join(dir, stateFile), aead: aead, state: map[ipn.StateKey][]byte{}}
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	n := aead.NonceSize()
	if len(data) < n {
		return s, errUnreadable
	}
	plain, err := aead.Open(nil, data[:n], data[n:], sealedFor)
	if err != nil || json.Unmarshal(plain, &s.state) != nil || s.state == nil {
		s.state = map[ipn.StateKey][]byte{}
		return s, errUnreadable
	}
	return s, nil
}

var errUnreadable = errors.New("the saved sign-in cannot be read")

func (s *sealed) ReadState(id ipn.StateKey) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.state[id]
	if !ok {
		return nil, ipn.ErrStateNotExist
	}
	return bytes.Clone(v), nil
}

func (s *sealed) WriteState(id ipn.StateKey, v []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.state)
	if v == nil {
		delete(next, id)
	} else {
		next[id] = bytes.Clone(v)
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.state = next
	return nil
}

func (s *sealed) save(state map[ipn.StateKey][]byte) error {
	plain, err := json.Marshal(state)
	if err != nil {
		return err
	}
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)
	f, err := os.CreateTemp(filepath.Dir(s.path), stateFile+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(s.aead.Seal(nonce, nonce, plain, sealedFor))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}
