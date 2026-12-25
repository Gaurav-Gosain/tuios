package session

import (
	"errors"
	"os"
	"path/filepath"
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

type deliveryStore struct {
	mu         sync.Mutex
	path       string
	file       fileSaver
	records    []deliveryRecord
	active     map[deliveryKey]bool
	unreadable bool
	loading    bool
}

func deliveriesPath() string {
	return filepath.Join(getResurrectionDir(), "outbox", "received.json")
}

func deliveryRecordOf(m *AgentMessage) (deliveryRecord, bool) {
	if m == nil || m.DeliveryID == "" {
		return deliveryRecord{}, false
	}
	return deliveryRecord{
		deliveryKey: deliveryKey{Peer: m.OriginLink, ID: m.DeliveryID},
		Message:     m.ID,
		Thread:      m.ThreadID,
		SentAt:      m.SentAt,
	}, true
}

func (b *agentBus) loadDeliveries() {
	s := &b.deliveries
	s.mu.Lock()
	s.path = deliveriesPath()
	s.file.stopSyncing()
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
		for _, r := range records {
			if _, ok := s.findLocked(r.deliveryKey); !ok {
				s.records = appendDeliveryRecord(s.records, r)
			}
		}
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
	valid := jsonx.Unmarshal(data, &records) == nil && records != nil
	for i := 0; valid && i < len(records); i++ {
		if records[i].ID == "" || records[i].Message == 0 {
			valid = false
		}
	}
	if valid {
		return records, nil
	}
	bad := path + ".corrupt-" + time.Now().UTC().Format("20060102T150405.000000000")
	if err := os.Rename(path, bad); err != nil {
		return nil, err
	}
	LogError("TUIOS moved damaged mail receipts to %s. Check for duplicate messages.", bad)
	return nil, nil
}

func (s *deliveryStore) findLocked(key deliveryKey) (deliveryRecord, bool) {
	for _, r := range s.records {
		if r.deliveryKey == key {
			return r, true
		}
	}
	return deliveryRecord{}, false
}

func (s *deliveryStore) recordLive(m *AgentMessage) {
	r, ok := deliveryRecordOf(m)
	if !ok {
		return
	}
	s.mu.Lock()
	s.records = appendDeliveryRecord(s.records, r)
	s.mu.Unlock()
}

//go:noinline
func collectDeliveryRecords(msgs []*AgentMessage) []deliveryRecord {
	var out []deliveryRecord
	for _, m := range msgs {
		if r, ok := deliveryRecordOf(m); ok {
			out = append(out, r)
		}
	}
	return out
}

func (s *deliveryStore) clearIndex() {
	s.mu.Lock()
	s.records = nil
	s.mu.Unlock()
}

//go:noinline
func (s *deliveryStore) rebuildFromBoxes(boxes map[string]*agentMailbox, archived []deliveryRecord, reset bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if reset {
		s.records = nil
	}
	for _, r := range archived {
		s.records = appendDeliveryRecord(s.records, r)
	}
	for _, mb := range boxes {
		for _, m := range mb.msgs {
			if r, ok := deliveryRecordOf(m); ok {
				s.records = appendDeliveryRecord(s.records, r)
			}
		}
	}
}

//go:noinline
func (s *deliveryStore) archivedNotIn(boxes map[string]*agentMailbox) []deliveryRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) == 0 {
		return nil
	}
	var out []deliveryRecord
	for _, r := range s.records {
		live := false
		for _, mb := range boxes {
			for _, m := range mb.msgs {
				if m.DeliveryID == r.ID && m.OriginLink == r.Peer {
					live = true
					break
				}
			}
			if live {
				break
			}
		}
		if !live {
			out = append(out, r)
		}
	}
	return out
}

//go:noinline
func (s *deliveryStore) writeCompat() {
	s.mu.Lock()
	path := s.path
	if path == "" || len(s.records) == 0 {
		s.mu.Unlock()
		return
	}
	data, err := jsonx.Marshal(s.records)
	s.mu.Unlock()
	if err != nil {
		return
	}
	s.file.stopSyncing()
	s.file.save(path, data)
	s.file.savedBy(time.Now().Add(saveReplyWait))
}

//go:noinline
func deliveryReply(session string, r deliveryRecord) map[string]any {
	return map[string]any{"type": "agent_message_sent", "session": session, "message_id": r.Message, "thread_id": r.Thread, "sent_at": r.SentAt}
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
	r, known := s.findLocked(key)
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

	var res map[string]any
	if known {
		res = deliveryReply(p.Session, r)
	} else {
		var verr *verbError
		res, verr = d.sendAgentMessage(cs, p, true)
		if verr != nil {
			return nil, verr
		}
	}
	if on, mail := d.log.state(); on && mail && !d.log.syncedBy(time.Now().Add(saveReplyWait)) {
		return nil, newVerbError(ErrVerbBusy, deliveryPending)
	}
	s.writeCompat()
	return res, nil
}
