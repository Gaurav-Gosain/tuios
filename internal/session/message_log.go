package session

import (
	"bufio"
	"bytes"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	messageLogWaste = 1 << 20
	messageLogTidy  = 10 * time.Minute
	messageLogRetry = 5 * time.Second
	mailKeptRead    = 24 * time.Hour
	messageLogWhat  = "the mail and the queued prompts"
)

type messageLog struct {
	mu       sync.Mutex
	path     string
	f        *os.File
	snapshot func(mail bool) (rows []*logRow, oldest int64)

	pending                []*logRow
	asked, written, synced uint64
	size, base             int64
	tail                   []byte
	tailTo                 uint64
	moved                  chan struct{}

	writing, syncing, renewing bool
	again, dirSync             bool
	frozen, noSync, failing    bool
	noMail, handed, swapping   bool

	timer *time.Timer
	due   time.Time
	retry *time.Timer
}

func messageLogPath() string {
	return filepath.Join(getResurrectionDir(), "messages", "messages.log")
}

func encodeLogRow(buf []byte, row *logRow) []byte {
	data, err := jsonx.Marshal(row)
	if err != nil {
		LogError("Could not write a message to the message log: %v", err)
		return buf
	}
	sum := strconv.FormatUint(uint64(crc32.ChecksumIEEE(data))|1<<32, 16)
	buf = append(buf, sum[1:]...)
	buf = append(buf, ' ')
	buf = append(buf, data...)
	return append(buf, '\n')
}

func decodeLogRow(line []byte) *logRow {
	if len(line) < 10 || line[8] != ' ' {
		return nil
	}
	sum, err := strconv.ParseUint(string(line[:8]), 16, 32)
	data := bytes.TrimSuffix(line[9:], []byte{'\n'})
	row := &logRow{}
	if err != nil || uint32(sum) != crc32.ChecksumIEEE(data) || jsonx.Unmarshal(data, row) != nil {
		return nil
	}
	return row
}

func readMessageLog(path string, each func(*logRow)) (good int64, damaged bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, true, err
	}
	defer func() { _ = f.Close() }()
	br := bufio.NewReaderSize(f, 64<<10)
	at, bad := int64(0), false
	for {
		line, err := br.ReadBytes('\n')
		at += int64(len(line))
		if err == io.EOF {
			return good, damaged, nil
		}
		if err != nil {
			return good, true, err
		}
		row := decodeLogRow(line)
		if row == nil {
			bad = true
			damaged = true
			continue
		}
		if !bad {
			good = at
		}
		each(row)
	}
}

func (l *messageLog) open(path string, good int64, snapshot func(mail bool) ([]*logRow, int64)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.path, l.snapshot, l.asked = path, snapshot, 1
	if good > 0 {
		if f, err := openMessageLog(path); err == nil && f.Truncate(good) == nil {
			l.f, l.size, l.base, l.written = f, good, good, 1
		}
	}
	l.failing = l.f == nil
	l.renewLocked()
}

func openMessageLog(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0)
}

func (l *messageLog) add(row *logRow) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.path == "" || l.frozen || l.noMail && row.isMail() {
		return
	}
	l.pending = append(l.pending, row)
	l.asked++
	if row.frees() {
		l.tidyByLocked(time.Now().Add(messageLogTidy))
	}
	l.writeLocked()
}

func (l *messageLog) writeLocked() {
	if l.writing || l.failing || l.frozen || len(l.pending) == 0 {
		return
	}
	l.writing = true
	go l.write()
}

func (l *messageLog) movedLocked() {
	if l.moved != nil {
		close(l.moved)
		l.moved = nil
	}
}

func (l *messageLog) write() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for len(l.pending) > 0 && !l.failing {
		rows, upTo, f := l.pending, l.asked, l.f
		l.pending = nil
		l.mu.Unlock()
		var buf []byte
		for _, row := range rows {
			buf = encodeLogRow(buf, row)
		}
		_, err := f.Write(buf)
		l.mu.Lock()
		if l.renewing {
			l.tail, l.tailTo = append(l.tail, buf...), upTo
		}
		if err != nil {
			_ = f.Truncate(l.size)
			l.failLocked(err)
			break
		}
		l.size += int64(len(buf))
		l.written = max(l.written, upTo)
		l.movedLocked()
		l.syncLocked()
		if l.size > 2*l.base+messageLogWaste {
			l.renewLocked()
		}
	}
	l.writing = false
	l.movedLocked()
}

func (l *messageLog) failLocked(err error) {
	if !l.failing {
		LogError("TUIOS cannot save messages and queued prompts to %s. Check the disk. A crash can lose them. %v", l.path, err)
	}
	l.failing = true
	l.movedLocked()
	if l.retry == nil && !l.frozen {
		l.retry = time.AfterFunc(messageLogRetry, func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.retry = nil
			if l.failing {
				l.renewLocked()
			}
		})
	}
}

func (l *messageLog) syncLocked() {
	if l.syncing || l.noSync || l.failing || l.swapping || l.f == nil || l.synced >= l.written {
		return
	}
	l.syncing = true
	go l.sync()
}

func (l *messageLog) sync() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.synced < l.written && !l.noSync && !l.failing && !l.swapping && l.f != nil {
		f, upTo, dir := l.f, l.written, l.dirSync
		l.mu.Unlock()
		err := atomicfile.SyncFile(f)
		if err == nil && dir {
			atomicfile.SyncDir(filepath.Dir(l.path))
		}
		l.mu.Lock()
		if f != l.f || l.swapping {
			continue
		}
		if err != nil {
			l.failLocked(err)
			break
		}
		l.dirSync = l.dirSync && !dir
		l.synced = upTo
		l.movedLocked()
	}
	l.syncing = false
	l.movedLocked()
}

func (l *messageLog) renew() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.renewLocked()
}

func (l *messageLog) renewLocked() {
	if l.path == "" || l.frozen || l.handed {
		return
	}
	if l.renewing || l.noSync {
		l.again = true
		return
	}
	l.renewing, l.again, l.tail, l.tailTo = true, false, nil, 0
	if l.failing {
		l.pending = nil
	}
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	go l.runRenew(l.asked, !l.noMail)
}

func (l *messageLog) runRenew(upTo uint64, mail bool) {
	rows, oldest := l.snapshot(mail)
	var buf []byte
	for _, row := range rows {
		buf = encodeLogRow(buf, row)
	}
	_, gone := os.Lstat(l.path)
	tmp, err := newMessageLogFile(l.path, buf, gone == nil)
	if tmp != "" {
		defer func() { _ = os.Remove(tmp) }()
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.swapping = true
	if tail := l.tail; err == nil && l.synced > upTo {
		l.tail = nil
		l.mu.Unlock()
		buf = append(buf, tail...)
		err = appendToFile(tmp, tail, true)
		l.mu.Lock()
	}
	for err == nil && l.writing && !l.frozen {
		l.waitLocked(time.Now().Add(time.Second))
	}
	if err == nil && !l.frozen {
		err = l.swapLocked(tmp, buf, upTo)
	}
	l.renewing, l.swapping, l.tail = false, false, nil
	switch {
	case l.frozen:
	case err != nil && l.failing:
		l.failLocked(err)
	case err != nil:
		LogError("TUIOS cannot make a new message log. It keeps the old one. %v", err)
		l.tidyByLocked(time.Now().Add(messageLogTidy))
	case oldest > 0:
		l.tidyByLocked(time.Unix(0, oldest).Add(mailKeptRead + time.Hour))
	}
	l.movedLocked()
	l.writeLocked()
	l.syncLocked()
	if l.again {
		l.renewLocked()
	}
}

func (l *messageLog) swapLocked(tmp string, data []byte, upTo uint64) error {
	old, tail := l.f, l.tail
	l.writing, l.f = true, nil
	l.mu.Unlock()
	err := appendToFile(tmp, tail, false)
	if old != nil {
		_ = old.Close()
	}
	if err == nil {
		err = os.Rename(tmp, l.path)
	}
	f, oerr := openMessageLog(l.path)
	l.mu.Lock()
	l.writing = false
	if oerr != nil {
		l.failing = true
		return oerr
	}
	l.f = f
	if err != nil {
		return err
	}
	l.size = int64(len(data) + len(tail))
	l.base = l.size
	l.failing, l.dirSync = false, true
	l.written = max(l.written, upTo, l.tailTo)
	l.synced = min(l.synced, upTo-1)
	return nil
}

func appendToFile(path string, data []byte, sync bool) error {
	if len(data) == 0 {
		return nil
	}
	f, err := openMessageLog(path)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil && sync {
		err = atomicfile.SyncFile(f)
	}
	return errors.Join(err, f.Close())
}

func newMessageLogFile(path string, data []byte, sync bool) (string, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(data); err == nil && sync {
		err = atomicfile.SyncFile(f)
	}
	return f.Name(), errors.Join(err, f.Close())
}

func (l *messageLog) tidyByLocked(at time.Time) {
	if l.timer != nil && !at.Before(l.due) || l.path == "" || l.frozen {
		return
	}
	if l.timer != nil {
		l.timer.Stop()
	}
	l.due = at
	l.timer = time.AfterFunc(max(time.Until(at), messageLogTidy), l.renew)
}

func (l *messageLog) waitLocked(deadline time.Time) bool {
	left := time.Until(deadline)
	if left <= 0 {
		return false
	}
	if l.moved == nil {
		l.moved = make(chan struct{})
	}
	moved := l.moved
	l.mu.Unlock()
	late := time.NewTimer(left)
	select {
	case <-moved:
	case <-late.C:
	}
	late.Stop()
	l.mu.Lock()
	return true
}

func (l *messageLog) writtenBy(deadline time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	want := l.asked
	if l.failing && l.written < want {
		l.renewLocked()
	}
	for l.written < want {
		if l.failing && !l.renewing || !l.waitLocked(deadline) {
			return false
		}
	}
	return !l.frozen || l.path == ""
}

func (l *messageLog) syncedBy(deadline time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failing && !l.renewing {
		l.renewLocked()
	}
	for want := l.asked; l.synced < want; {
		if l.noSync || l.frozen || l.failing && !l.renewing || !l.waitLocked(deadline) {
			return false
		}
	}
	return true
}

func (l *messageLog) state() (on, mail bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.path != "", !l.noMail
}

func (l *messageLog) syncingPaused() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.noSync
}

func (l *messageLog) setMail(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.noMail == !on {
		return
	}
	l.noMail = !on
	if l.noMail {
		l.pending = sortx.DeleteFunc(l.pending, (*logRow).isMail)
	}
	l.renewLocked()
	l.again = l.again || l.renewing
}

func (l *messageLog) freeze(deadline time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.writing || l.written < l.asked && l.path != "" && (!l.failing || l.renewing) {
		if !l.waitLocked(deadline) {
			break
		}
	}
	l.frozen = true
	for _, t := range []*time.Timer{l.timer, l.retry} {
		if t != nil {
			t.Stop()
		}
	}
	l.movedLocked()
}

func (l *messageLog) stopSyncing() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.noSync = true
	l.movedLocked()
}

func (l *messageLog) syncAgain() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.noSync = false
	if l.handed || l.again {
		l.handed = false
		l.renewLocked()
	}
	l.syncLocked()
}

func (l *messageLog) handOver(deadline time.Time) bool {
	if !l.syncDoneBy(deadline) {
		return false
	}
	l.mu.Lock()
	l.handed = true
	l.mu.Unlock()
	l.add(&logRow{Op: rowHandOver})
	return l.writtenBy(deadline)
}

func (l *messageLog) syncDoneBy(deadline time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.syncing || l.renewing {
		if !l.waitLocked(deadline) {
			return false
		}
	}
	return true
}

func (l *messageLog) savedBy(deadline time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	want := l.asked
	for l.path != "" && (!l.failing || l.renewing) && (l.written < want && !l.frozen || l.synced < min(want, l.written) && !l.noSync) {
		if !l.waitLocked(deadline) {
			break
		}
	}
	return l.path == "" || l.written >= want && (l.noSync || l.failing || l.synced >= want)
}

func (l *messageLog) unsaved() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.path != "" && l.written < l.asked
}
