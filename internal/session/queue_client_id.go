package session

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

const queueClientIDMax = 128

const (
	queueDedupKeep = 256
	queueDedupMost = 4096
)

const queueDedupAge = 7 * 24 * time.Hour

type queueDedupKey struct {
	kind, peer, window string
	target             string
	id                 string
}

func newQueueDedupKey(o queueOrigin, target, id string) queueDedupKey {
	return queueDedupKey{kind: o.kind, peer: o.peer, window: o.window, target: target, id: id}
}

func (k queueDedupKey) caller() queueDedupKey {
	return queueDedupKey{kind: k.kind, peer: k.peer, window: k.window}
}

type queueDedup struct {
	mu     sync.Mutex
	seen   map[queueDedupKey]queueDedupEntry
	order  []queueDedupKey
	counts map[queueDedupKey]int
}

type queueDedupEntry struct {
	res    queuedResult
	at     time.Time
	digest string
}

func requestDigest(fields ...any) string {
	raw, err := jsonx.Marshal(fields)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

func queueDigest(text string, parts []queuePart) string {
	blocks := slices.DeleteFunc(slices.Clone(parts), func(p queuePart) bool { return p.Kind == queuePartText })
	return requestDigest(text, slices.Concat([]queuePart{}, blocks))
}

func requestIDReused(param, stored, digest string) *verbError {
	if stored == "" || digest == "" || stored == digest {
		return nil
	}
	return verbErrParam(ErrVerbInvalidParams, param+" already belongs to another message", param, "Nothing was sent. Use a new ID for a new message. Repeat an ID only with the same message.")
}

func (q *queueDedup) once(key queueDedupKey, digest string, now time.Time, queue func() (queuedResult, *verbError)) (res queuedResult, repeat bool, verr *verbError) {
	q.mu.Lock()
	defer q.mu.Unlock()
	old, known := q.seen[key]
	if known && now.Sub(old.at) < queueDedupAge {
		if verr := requestIDReused("client_id", old.digest, digest); verr != nil {
			return queuedResult{}, false, verr
		}
		return old.res, true, nil
	}
	res, verr = queue()
	if verr != nil {
		return res, false, verr
	}
	q.keepLocked(key, queueDedupEntry{res: res, at: now, digest: digest})
	return res, false, nil
}

func (q *queueDedup) keepLocked(key queueDedupKey, e queueDedupEntry) {
	if q.seen == nil {
		q.seen = make(map[queueDedupKey]queueDedupEntry)
	}
	if _, known := q.seen[key]; known {
		q.dropLocked(slices.Index(q.order, key))
	}
	if q.counts == nil {
		q.counts = make(map[queueDedupKey]int)
	}
	caller := key.caller()
	q.counts[caller]++
	q.seen[key] = e
	q.order = append(q.order, key)
	for len(q.order) > 0 && e.at.Sub(q.seen[q.order[0]].at) >= queueDedupAge {
		q.dropLocked(0)
	}
	maxCount := q.counts[caller]
	if maxCount <= queueDedupKeep {
		if len(q.order) <= queueDedupMost {
			return
		}
		for _, n := range q.counts {
			maxCount = max(maxCount, n)
		}
	}
	dropIdx := -1
	for i, k := range q.order {
		match := q.counts[k.caller()] == maxCount
		if q.counts[caller] == maxCount {
			match = k.caller() == caller
		}
		if match {
			dropIdx = i
			break
		}
	}
	q.dropLocked(dropIdx)
}

func (q *queueDedup) dropLocked(i int) {
	caller := q.order[i].caller()
	q.counts[caller]--
	if q.counts[caller] == 0 {
		delete(q.counts, caller)
	}
	delete(q.seen, q.order[i])
	q.order = slices.Delete(q.order, i, i+1)
}

func (k queueDedupKey) client() *logClient {
	return &logClient{Kind: k.kind, Peer: k.peer, Window: k.window, Target: k.target, ID: k.id}
}

func (q *queueDedup) savedRows(now time.Time) (rows []*logRow) {
	for _, c := range q.clients(now) {
		rows = append(rows, &logRow{Op: rowClient, Client: c})
	}
	return rows
}

func (q *queueDedup) clients(now time.Time) (clients []*logClient) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, k := range q.order {
		if e := q.seen[k]; now.Sub(e.at) < queueDedupAge {
			c := k.client()
			c.Prompt, c.Position, c.At = e.res.ID, e.res.Position, e.at.UnixNano()
			c.Delivering, c.Parts, c.Digest = e.res.Delivering, e.res.Parts, e.digest
			clients = append(clients, c)
		}
	}
	return clients
}

func (q *queueDedup) restore(clients []*logClient) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, c := range clients {
		k := queueDedupKey{kind: c.Kind, peer: c.Peer, window: c.Window, target: c.Target, id: c.ID}
		at := time.Unix(0, c.At)
		if prev, known := q.seen[k]; !known || at.After(prev.at) {
			q.keepLocked(k, queueDedupEntry{res: queuedResult{ID: c.Prompt, Position: c.Position, Queued: c.Position, Delivering: c.Delivering, Parts: c.Parts}, at: at, digest: c.Digest})
		}
	}
}

func queueDedupNow() time.Time {
	now := time.Now()
	if path := testknob.String("queue_dedup_skew"); path != "" {
		if b, err := os.ReadFile(path); err == nil {
			if h, err := strconv.Atoi(string(b)); err == nil {
				return now.Add(time.Duration(h) * time.Hour)
			}
		}
	}
	return now
}

func (d *Daemon) captureQueues(dr *handoffDaemon) {
	dr.Queue = d.queue.handoffState()
	dr.QueueClients = d.queueDedup.clients(queueDedupNow())
}

func (d *Daemon) restoreQueues(dr *handoffDaemon) {
	d.queue.restore(dr.Queue)
	d.queueDedup.restore(dr.QueueClients)
}
