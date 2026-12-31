package session

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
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
	Message  uint64 `json:"message"`
	Thread   uint64 `json:"thread"`
	SentAt   int64  `json:"sent_at"`
	To       string `json:"to,omitempty"`
	Held     bool   `json:"held,omitempty"`
	Session  string `json:"session,omitempty"`
	Kind     string `json:"kind,omitempty"`
	ToName   string `json:"to_name,omitempty"`
	From     string `json:"from,omitempty"`
	ReplyTo  uint64 `json:"reply_to,omitempty"`
	Missing  bool   `json:"missing,omitempty"`
	Host     string `json:"host,omitempty"`
	Verified bool   `json:"verified,omitempty"`
	Claimed  bool   `json:"claimed,omitempty"`
	HeldFor  string `json:"held_for,omitempty"`
	Digest   string `json:"digest,omitempty"`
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
		To:          m.To,
		Held:        m.Held,
		Session:     m.Session, Kind: m.Kind, ToName: m.ToLabel, From: m.From,
		ReplyTo: m.ReplyTo, Missing: m.ReplyToMissing, Host: m.OriginHost,
		Verified: m.VerifiedHuman, Claimed: m.ClaimedHuman, HeldFor: m.HeldFor,
		Digest: m.DeliveryDigest,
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
		if len(records) > 0 {
			extra := make([]deliveryRecord, 0, len(records))
			for _, r := range records {
				if _, ok := s.findLocked(r.deliveryKey); !ok {
					extra = append(extra, r)
				}
			}
			if len(extra) > 0 {
				s.records = mergeDeliveryRecords(append(s.records, extra...))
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

//go:noinline
func mergeDeliveryRecords(records []deliveryRecord) []deliveryRecord {
	if len(records) == 0 {
		return nil
	}
	sort.Slice(records, func(i, j int) bool {
		a, b := records[i], records[j]
		if a.Message != b.Message {
			return a.Message < b.Message
		}
		if a.Peer != b.Peer {
			return a.Peer < b.Peer
		}
		return a.ID < b.ID
	})
	seen := make(map[deliveryKey]bool, len(records))
	keep := make([]deliveryRecord, 0, len(records))
	for i := len(records) - 1; i >= 0; i-- {
		r := records[i]
		if seen[r.deliveryKey] {
			continue
		}
		seen[r.deliveryKey] = true
		keep = append(keep, r)
	}
	for i, j := 0, len(keep)-1; i < j; i, j = i+1, j-1 {
		keep[i], keep[j] = keep[j], keep[i]
	}
	return trimDeliveryRecords(keep)
}

func trimDeliveryRecords(list []deliveryRecord) []deliveryRecord {
	if len(list) <= deliveryHistory {
		return list
	}
	count, drop := map[string]int{}, map[string]int{}
	for _, r := range list {
		count[r.Peer]++
	}
	for range len(list) - deliveryHistory {
		most := list[0].Peer
		for peer, n := range count {
			if n > count[most] || n == count[most] && peer < most {
				most = peer
			}
		}
		count[most]--
		drop[most]++
	}
	keep := list[:0]
	for _, r := range list {
		if drop[r.Peer] > 0 {
			drop[r.Peer]--
			continue
		}
		keep = append(keep, r)
	}
	return keep
}

//go:noinline
func (s *deliveryStore) rebuildFromBoxes(boxes map[string]*agentMailbox, archived []deliveryRecord, reset bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var merged []deliveryRecord
	if !reset {
		merged = append(merged, s.records...)
	}
	merged = append(merged, archived...)
	for _, mb := range boxes {
		for _, m := range mb.msgs {
			if r, ok := deliveryRecordOf(m); ok {
				merged = append(merged, r)
			}
		}
	}
	s.records = mergeDeliveryRecords(merged)
}

//go:noinline
func (s *deliveryStore) archivedNotIn(boxes map[string]*agentMailbox) []deliveryRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) == 0 {
		return nil
	}
	want := make(map[deliveryKey]bool, len(s.records))
	for _, r := range s.records {
		want[r.deliveryKey] = true
	}
	for _, mb := range boxes {
		for _, m := range mb.msgs {
			if m.DeliveryID == "" {
				continue
			}
			key := deliveryKey{Peer: m.OriginLink, ID: m.DeliveryID}
			if want[key] {
				delete(want, key)
				if len(want) == 0 {
					return nil
				}
			}
		}
	}
	out := make([]deliveryRecord, 0, len(want))
	for _, r := range s.records {
		if want[r.deliveryKey] {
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
	if r.Kind != "" {
		return sentMailReply(r.Session, AgentMessage{
			ID: r.Message, ThreadID: r.Thread, SentAt: r.SentAt, To: r.To, Held: r.Held,
			Kind: r.Kind, ToLabel: r.ToName, From: r.From, ReplyTo: r.ReplyTo, ReplyToMissing: r.Missing,
			Origin: AgentOriginLink, OriginHost: r.Host, VerifiedHuman: r.Verified, ClaimedHuman: r.Claimed, HeldFor: r.HeldFor,
		})
	}
	return map[string]any{"type": "agent_message_sent", "session": session, "message_id": r.Message, "thread_id": r.Thread, "sent_at": r.SentAt, "to": r.To, "held": r.Held}
}

func mailDigest(p sendAgentMessageParams) string {
	if p.From == taskByDaemon {
		return requestDigest(p.Session, p.To, p.From)
	}
	return requestDigest(p.Session, p.To, p.From, p.Subject, p.Text, p.ReplyTo, p.Parts)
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
	p.digest = mailDigest(p)
	s.mu.Lock()
	if s.active[key] {
		s.mu.Unlock()
		return nil, newVerbError(ErrVerbBusy, deliveryPending)
	}
	r, known := s.findLocked(key)
	if verr := requestIDReused("delivery_id", r.Digest, p.digest); verr != nil {
		s.mu.Unlock()
		return nil, verr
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
		if d.log.syncingPaused() && d.log.writtenBy(time.Now().Add(saveReplyWait)) {
			s.writeCompat()
		}
		return nil, newVerbError(ErrVerbBusy, deliveryPending)
	}
	s.writeCompat()
	return res, nil
}
