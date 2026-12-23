package session

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	deliveryHistory = 8 * outboxMaxTotal
	deliveryPending = "The receiver cannot confirm this delivery yet. Retry with the same delivery ID."
)

type deliveryKey struct {
	Peer string `json:"peer"`
	ID   string `json:"id"`
}

type deliveryRecord struct {
	deliveryKey
	Message uint64 `json:"message"`
	Thread  uint64 `json:"thread"`
	SentAt  int64  `json:"sent_at"`
}

// Receipts survive a restart independently of the in-memory inbox. Keep only
// identifiers, never the message body, attachments or sender's claimed name.
type deliveryStore struct {
	mu         sync.Mutex
	path       string
	file       fileSaver
	records    []deliveryRecord
	active     map[deliveryKey]bool
	unreadable bool
	loading    bool
}

func (b *agentBus) loadDeliveries() {
	s := &b.deliveries
	s.mu.Lock()
	s.path = filepath.Join(getResurrectionDir(), "outbox", "received.json")
	s.unreadable = true
	s.mu.Unlock()
	b.recoverDeliveries()
}

func (b *agentBus) recoverDeliveries() bool {
	s := &b.deliveries
	s.mu.Lock()
	if !s.unreadable {
		s.mu.Unlock()
		return true
	}
	if s.loading {
		s.mu.Unlock()
		return false
	}
	s.loading = true
	path := s.path
	s.mu.Unlock()
	records, err := readReceipts(path)
	if err == nil {
		b.mu.Lock()
		for _, r := range records {
			b.nextID = max(b.nextID, r.Message)
		}
		b.mu.Unlock()
	} else {
		LogError("TUIOS cannot read mail receipts. Check %s. TUIOS retries when mail arrives. %v", path, err)
	}
	s.mu.Lock()
	if err == nil {
		s.records = records
		s.unreadable = false
	}
	s.loading = false
	s.mu.Unlock()
	return err == nil
}

func readReceipts(path string) ([]deliveryRecord, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []deliveryRecord
	if jsonx.Unmarshal(data, &records) == nil && records != nil && !slices.ContainsFunc(records, func(r deliveryRecord) bool { return r.ID == "" || r.Message == 0 }) {
		return records, nil
	}
	bad := path + ".corrupt-" + time.Now().UTC().Format("20060102T150405.000000000")
	if err := os.Rename(path, bad); err != nil {
		return nil, err
	}
	LogError("TUIOS moved damaged mail receipts to %s. Check for duplicate messages.", bad)
	return nil, nil
}

func (s *deliveryStore) saveLocked() {
	data, err := jsonx.Marshal(s.records)
	if err == nil {
		s.file.save(s.path, data)
	}
}

func (d *Daemon) receiveDelivery(cs *connState, p sendAgentMessageParams) (any, *verbError) {
	if !cs.viaLink || p.Host != "" || len(p.DeliveryID) > 80 {
		return nil, invalidParam("delivery_id", "only a link can supply a delivery ID of up to 80 bytes")
	}
	if !d.agents.recoverDeliveries() {
		return nil, newVerbError(ErrVerbBusy, deliveryPending)
	}
	s := &d.agents.deliveries
	key := deliveryKey{Peer: cs.linkPeer, ID: p.DeliveryID}
	s.mu.Lock()
	if s.active[key] {
		s.mu.Unlock()
		return nil, newVerbError(ErrVerbBusy, deliveryPending)
	}
	if i := slices.IndexFunc(s.records, func(r deliveryRecord) bool { return r.deliveryKey == key }); i >= 0 {
		r := s.records[i]
		s.mu.Unlock()
		return s.confirm(map[string]any{"type": "agent_message_sent", "session": p.Session, "message_id": r.Message, "thread_id": r.Thread, "sent_at": r.SentAt})
	}
	if s.active == nil {
		s.active = make(map[deliveryKey]bool)
	}
	s.active[key] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.active, key)
		s.mu.Unlock()
	}()

	res, verr := d.sendAgentMessage(cs, p, true)
	if verr != nil {
		return nil, verr
	}
	r := deliveryRecord{deliveryKey: key, Message: res["message_id"].(uint64), Thread: res["thread_id"].(uint64), SentAt: res["sent_at"].(int64)}
	s.mu.Lock()
	if len(s.records) >= deliveryHistory {
		s.records = s.records[len(s.records)-deliveryHistory+1:]
	}
	s.records = append(s.records, r)
	s.saveLocked()
	s.mu.Unlock()
	return s.confirm(res)
}

func (s *deliveryStore) confirm(res map[string]any) (any, *verbError) {
	s.file.retry()
	if !s.file.savedBy(time.Now().Add(saveReplyWait)) {
		return nil, newVerbError(ErrVerbBusy, deliveryPending)
	}
	return res, nil
}
