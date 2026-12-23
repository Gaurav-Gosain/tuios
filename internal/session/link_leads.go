package session

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
)

// AccessLinkLead is another machine whose agents want to lead the agents that
// they started here. The person allows the key of that machine's link, and a
// machine that uses the same name with another key asks again. It is asked only
// for a link that is not pinned with --as.
const AccessLinkLead = "link-lead"

const accessLeadAgents = "lead"

const (
	linkKeySize          = 32
	accessMaxLeadRefused = 3
)

type linkKeys struct {
	mu     sync.Mutex
	secret []byte
}

func linkKeyPath() string {
	return filepath.Join(getResurrectionDir(), "access", "link.key")
}

func (k *linkKeys) load() ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.secret) == linkKeySize {
		return k.secret, nil
	}
	if data, err := os.ReadFile(linkKeyPath()); err == nil && len(data) == linkKeySize {
		k.secret = data
		return data, nil
	}
	secret := make([]byte, linkKeySize)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	if err := atomicfile.WritePrivate(linkKeyPath(), secret, true); err != nil {
		return nil, err
	}
	k.secret = secret
	return secret, nil
}

func (d *Daemon) linkKeyFor(host string) string {
	h, err := d.federation.Table().Lookup(host)
	if err != nil {
		return ""
	}
	secret, err := d.linkKeys.load()
	if err != nil {
		LogError("No key for the link to %s, so its machine cannot let agents here lead: %v", host, err)
		return ""
	}
	mac := hmac.New(sha256.New, secret)
	for _, part := range append([]string{"tuios link key", h.Addr}, h.SSHOptions...) {
		mac.Write([]byte(part))
		mac.Write([]byte{0})
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func validLinkKey(key string) bool {
	raw, err := hex.DecodeString(key)
	return err == nil && len(raw) == sha256.Size
}

func linkKeyDigest(key string) string {
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("tuios link key digest\x00" + key))
	return hex.EncodeToString(sum[:])
}

func (r *accessRecord) sameLinkLead(machine, key string) bool {
	return r.Kind == AccessLinkLead && r.Key == key && strings.EqualFold(r.Machine, machine)
}

func (d *Daemon) linkMayLead(machine, key string) bool {
	if key == "" {
		return false
	}
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.records, func(r *accessRecord) bool {
		return r.State == AccessAllowed && r.sameLinkLead(machine, key)
	})
}

func (d *Daemon) askLinkLead(l LinkLead) {
	if l.Pinned || l.Key == "" || l.Machine == "" {
		return
	}
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	refused, changed := 0, false
	for _, r := range s.records {
		if r.sameLinkLead(l.Machine, l.Key) {
			return
		}
		if r.Kind == AccessLinkLead && strings.EqualFold(r.Machine, l.Machine) {
			switch r.State {
			case AccessRefused:
				refused++
			case AccessAllowed:
				changed = true
			}
		}
	}
	if refused >= accessMaxLeadRefused {
		LogBasic("Access %s for %s not asked: the person refused %d keys of that name", AccessLinkLead, l.Machine, refused)
		return
	}
	r := &accessRecord{
		ID: newApprovalID(), Kind: AccessLinkLead, Access: accessLeadAgents, Machine: l.Machine, Key: l.Key,
		Unsure: true, Changed: changed, At: time.Now().UnixNano(),
	}
	if verr := d.openAccessLocked(r); verr != nil {
		LogBasic("Access %s for %s not asked: %s", AccessLinkLead, l.Machine, verr.Message)
	}
}

func (s *accessStore) replaceLinkLeadLocked(now *accessRecord) {
	s.dropLocked(func(r *accessRecord) bool {
		return r != now && r.Kind == AccessLinkLead && r.State == AccessAllowed && strings.EqualFold(r.Machine, now.Machine)
	})
}

func linkLeadWords(machine string) accessWords {
	return accessWords{
		wants: "lead agents here",
		title: "Let agents on " + machine + " lead agents here?",
		meaning: []string{
			"An agent on " + machine + " can then direct the agents that it starts here. They follow its messages as from their lead.",
			"This gives " + machine + " no other access.",
		},
	}
}
