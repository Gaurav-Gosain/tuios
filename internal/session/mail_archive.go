package session

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const mailArchiveMaxBytes = 4 << 20

const mailArchiveThreads = 1024

type mailArchive struct {
	mu      sync.Mutex
	on      bool
	pending []archiveLine
	writing bool
	wmu     sync.Mutex
	dir     string
}

type archiveLine struct {
	session string
	line    []byte
}

func (a *mailArchive) folder() string {
	if a.dir != "" {
		return a.dir
	}
	return filepath.Join(getResurrectionDir(), "mail")
}

func (a *mailArchive) path(session string) (string, error) {
	return stateJoin(a.folder(), session, ".jsonl")
}

func (a *mailArchive) setOn(on bool) {
	a.mu.Lock()
	a.on = on
	if !on {
		a.pending = nil
	}
	a.mu.Unlock()
}

func (a *mailArchive) isOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.on
}

func (a *mailArchive) add(session string, gone []*AgentMessage) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.on {
		return
	}
	for _, m := range gone {
		if m.Kind != agentMsgDirect {
			continue
		}
		line, err := jsonx.Marshal(m)
		if err != nil {
			continue
		}
		a.pending = append(a.pending, archiveLine{session: session, line: line})
	}
	if len(a.pending) > 0 && !a.writing {
		a.writing = true
		go a.drain()
	}
}

func (a *mailArchive) drain() {
	for {
		a.wmu.Lock()
		a.mu.Lock()
		batch := a.pending
		a.pending = nil
		if len(batch) == 0 {
			a.writing = false
			a.mu.Unlock()
			a.wmu.Unlock()
			return
		}
		a.mu.Unlock()
		for len(batch) > 0 {
			session := batch[0].session
			var lines [][]byte
			rest := batch[:0:0]
			for _, l := range batch {
				if l.session == session {
					lines = append(lines, l.line)
				} else {
					rest = append(rest, l)
				}
			}
			if err := a.write(session, lines); err != nil {
				logPrintf("Mail archive: session %s: %v", session, err)
			}
			batch = rest
		}
		a.wmu.Unlock()
	}
}

func (a *mailArchive) write(session string, lines [][]byte) error {
	path, err := a.path(session)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var size int64
	if st, err := os.Stat(path); err == nil {
		size = st.Size()
	}
	var buf bytes.Buffer
	for len(lines) > 0 {
		buf.Reset()
		for len(lines) > 0 {
			next := size + int64(buf.Len()+len(lines[0])+1)
			if next > mailArchiveMaxBytes && size+int64(buf.Len()) > 0 {
				break
			}
			buf.Write(lines[0])
			buf.WriteByte('\n')
			lines = lines[1:]
		}
		if buf.Len() > 0 {
			if err := appendFile(path, buf.Bytes()); err != nil {
				return err
			}
		}
		if len(lines) > 0 {
			if err := os.Rename(path, path+".1"); err != nil {
				return err
			}
			size = 0
		}
	}
	return nil
}

func appendFile(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, werr := f.Stat()
	if werr == nil && info.Size() > 0 {
		var last [1]byte
		if _, werr = f.ReadAt(last[:], info.Size()-1); werr == nil && last[0] != '\n' {
			_, werr = f.Write([]byte{'\n'})
		}
	}
	if werr == nil {
		_, werr = f.Write(b)
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

func (a *mailArchive) forget(session string) {
	a.mu.Lock()
	a.pending = sortx.DeleteFunc(a.pending, func(l archiveLine) bool { return l.session == session })
	a.mu.Unlock()
	a.wmu.Lock()
	defer a.wmu.Unlock()
	path, err := a.path(session)
	if err != nil {
		return
	}
	for _, p := range []string{path, path + ".1"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			logPrintf("Mail archive: remove %s: %v", p, err)
		}
	}
}

func (a *mailArchive) renameLocked(old, name string) {
	a.mu.Lock()
	for i := range a.pending {
		if a.pending[i].session == old {
			a.pending[i].session = name
		}
	}
	a.mu.Unlock()
	from, err1 := a.path(old)
	to, err2 := a.path(name)
	if err1 != nil || err2 != nil {
		return
	}
	for _, sfx := range []string{"", ".1"} {
		if err := os.Rename(from+sfx, to+sfx); err != nil && !errors.Is(err, fs.ErrNotExist) {
			logPrintf("Mail archive: rename %s: %v", from+sfx, err)
		}
	}
}

func (a *mailArchive) read(session string, limit int, keep func(*AgentMessage) bool) ([]AgentMessage, int, error) {
	a.wmu.Lock()
	defer a.wmu.Unlock()
	path, err := a.path(session)
	if err != nil {
		return nil, 0, err
	}
	var out []AgentMessage
	for _, p := range []string{path + ".1", path} {
		f, err := os.Open(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), agentMsgMaxText*8)
		for sc.Scan() {
			var m AgentMessage
			if jsonx.Unmarshal(sc.Bytes(), &m) != nil {
				continue
			}
			if keep(&m) {
				out = append(out, m)
			}
		}
		err = sc.Err()
		_ = f.Close()
		if err != nil {
			return nil, 0, err
		}
	}
	a.mu.Lock()
	pending := append([]archiveLine(nil), a.pending...)
	a.mu.Unlock()
	for _, l := range pending {
		if l.session != session {
			continue
		}
		var m AgentMessage
		if jsonx.Unmarshal(l.line, &m) == nil && keep(&m) {
			out = append(out, m)
		}
	}
	total := len(out)
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, total, nil
}

func (mb *agentMailbox) noteEvictedThreads(gone []*AgentMessage) {
	for _, m := range gone {
		if mb.evictedThread == nil {
			mb.evictedThread = map[uint64]uint64{}
		}
		mb.evictedThread[m.ID] = m.ThreadID
		mb.evictedOrder = append(mb.evictedOrder, m.ID)
	}
	for len(mb.evictedOrder) > mailArchiveThreads {
		delete(mb.evictedThread, mb.evictedOrder[0])
		mb.evictedOrder = mb.evictedOrder[1:]
	}
}

func (mb *agentMailbox) restoreEvictedThreads(pairs [][2]uint64) {
	for _, pair := range pairs {
		mb.noteEvictedThreads([]*AgentMessage{{ID: pair[0], ThreadID: pair[1]}})
	}
}

// SetMailArchive applies [agents.mail] archive.
func (d *Daemon) SetMailArchive(on bool) {
	d.agents.archive.setOn(on)
	d.log.setMail(on)
	if !on {
		removeCopies(ResurrectionArchiveDir(), "messages.log.", ".bak")
	}
}
