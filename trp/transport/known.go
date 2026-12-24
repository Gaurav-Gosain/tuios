package transport

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	knownFor     = 30 * 24 * time.Hour
	knownRefresh = time.Hour
	maxKnown     = 256

	maxKnownLines = 4096
)

type knownStore struct {
	path string

	mu     sync.Mutex
	seen   map[string]time.Time
	dirty  bool
	saving bool
	saved  sync.WaitGroup
}

func newKnownStore(path string) *knownStore {
	s := &knownStore{path: path, seen: map[string]time.Time{}}
	if path == "" {
		return s
	}
	f, err := os.Open(path)
	if err != nil {
		return s
	}
	defer func() { _ = f.Close() }()
	now := time.Now()
	sc := bufio.NewScanner(f)
	for lines := 0; sc.Scan() && lines < maxKnownLines; lines++ {
		host, at, _ := strings.Cut(sc.Text(), " ")
		sec, err := strconv.ParseInt(at, 10, 64)
		ip := net.ParseIP(host)
		if err != nil || ip == nil {
			continue
		}
		if seen := time.Unix(sec, 0); fresh(seen, now) {
			s.keepLocked(knownKey(&net.UDPAddr{IP: ip}), seen)
		}
	}
	return s
}

func fresh(seen, now time.Time) bool {
	age := now.Sub(seen)
	return age > -knownRefresh && age <= knownFor
}

func (s *knownStore) has(host string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen, ok := s.seen[host]
	return ok && fresh(seen, now)
}

func (s *knownStore) add(host string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seen, ok := s.seen[host]; ok && fresh(seen, now) && now.Sub(seen) < knownRefresh {
		return
	}
	s.keepLocked(host, now)
	if s.path == "" {
		return
	}
	s.dirty = true
	if !s.saving {
		s.saving = true
		s.saved.Go(s.save)
	}
}

func (s *knownStore) save() {
	for {
		s.mu.Lock()
		if !s.dirty {
			s.saving = false
			s.mu.Unlock()
			return
		}
		s.dirty = false
		var b strings.Builder
		for host, seen := range s.seen {
			b.WriteString(host + " " + strconv.FormatInt(seen.Unix(), 10) + "\n")
		}
		s.mu.Unlock()
		writePrivate(s.path, b.String())
	}
}

func writePrivate(path, text string) {
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err != nil || cerr != nil || os.Rename(f.Name(), path) != nil {
		_ = os.Remove(f.Name())
	}
}

func (s *knownStore) keepLocked(host string, at time.Time) {
	s.seen[host] = at
	if len(s.seen) <= maxKnown {
		return
	}
	oldest := host
	for h, seen := range s.seen {
		if seen.Before(s.seen[oldest]) {
			oldest = h
		}
	}
	delete(s.seen, oldest)
}
