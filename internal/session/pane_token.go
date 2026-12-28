package session

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	paneTokenBytes = 16
	maxPaneProofs  = 8
	proofStartLen  = 16
)

func newPaneTokenKey() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil
	}
	return key
}

// PaneToken is the token a pane with windowID is started with, or "" when
// this manager has no key.
func (m *Manager) PaneToken(windowID string) string {
	if len(m.paneTokenKey) == 0 || windowID == "" {
		return ""
	}
	mac := hmac.New(sha256.New, m.paneTokenKey)
	mac.Write([]byte("tuios-pane-token\x00" + windowID))
	return hex.EncodeToString(mac.Sum(nil)[:paneTokenBytes])
}

func paneTokenProof(token string) string {
	sum := sha256.Sum256([]byte("tuios-pane-proof\x00" + token))
	return hex.EncodeToString(sum[:])
}

// VerifyPaneToken reports whether token is the one windowID's pane was
// started with. The comparison takes the same time whatever the token.
func (m *Manager) VerifyPaneToken(windowID, token string) bool {
	want := m.PaneToken(windowID)
	if want == "" || token == "" {
		return false
	}
	return hmac.Equal([]byte(want), []byte(token)) || m.wasPaneToken(windowID, token)
}

func (m *Manager) wasPaneToken(windowID, token string) bool {
	proof, known := []byte(paneTokenProof(token)), false
	for _, old := range m.oldProofs(windowID) {
		known = hmac.Equal([]byte(old), proof) || known
	}
	return known
}

func (m *Manager) oldProofs(windowID string) []string {
	m.paneProofsMu.Lock()
	defer m.paneProofsMu.Unlock()
	return m.paneProofs[windowID]
}

func (m *Manager) keepProofs(windowID string, proofs []string) {
	if len(proofs) == 0 {
		return
	}
	m.paneProofsMu.Lock()
	defer m.paneProofsMu.Unlock()
	if m.paneProofs == nil {
		m.paneProofs = make(map[string][]string)
	}
	m.paneProofs[windowID] = proofs[:min(len(proofs), maxPaneProofs)]
}

func (m *Manager) proofOf(windowID, start string) string {
	proofs := m.savedProofs(windowID)
	if len(proofs) == 0 {
		return ""
	}
	if start == "" {
		return proofs[0]
	}
	if len(start) < proofStartLen {
		return ""
	}
	for _, proof := range proofs {
		if strings.HasPrefix(proof, start) {
			return proof
		}
	}
	return ""
}

func (m *Manager) savedProofs(windowID string) []string {
	token := m.PaneToken(windowID)
	if token == "" {
		return nil
	}
	proofs := append([]string{paneTokenProof(token)}, m.oldProofs(windowID)...)
	return proofs[:min(len(proofs), maxPaneProofs)]
}
