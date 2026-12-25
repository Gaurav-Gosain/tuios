package session

import (
	"path/filepath"
	"testing"
	"time"
)

// TestConversationReadCacheExpiresWhileIdle verifies that cached transcript
// entries are released after the TTL without further reads and that no timer
// remains armed once the cache is empty.
func TestConversationReadCacheExpiresWhileIdle(t *testing.T) {
	conversationReadCache.mu.Lock()
	prevTTL := conversationCacheTTL
	conversationCacheTTL = 50 * time.Millisecond
	clear(conversationReadCache.entries)
	conversationReadCache.totalBytes = 0
	if conversationReadCache.timer != nil {
		conversationReadCache.timer.Stop()
		conversationReadCache.timer = nil
	}
	conversationReadCache.mu.Unlock()
	t.Cleanup(func() {
		conversationReadCache.mu.Lock()
		conversationCacheTTL = prevTTL
		clear(conversationReadCache.entries)
		conversationReadCache.totalBytes = 0
		if conversationReadCache.timer != nil {
			conversationReadCache.timer.Stop()
			conversationReadCache.timer = nil
		}
		conversationReadCache.mu.Unlock()
	})

	path := writeTranscript(t, filepath.Join(t.TempDir(), "p"), convA+".jsonl", ccRecord(t, "k1", "Q1", "A1"))
	cf := conversationFile{path: path, harness: "claude-code", format: "claude-code-jsonl"}
	if turns, _, err := cf.read(func([]ReadAgentTurn) bool { return false }); err != nil || len(turns) != 1 {
		t.Fatalf("initial read: %v (%d turns)", err, len(turns))
	}
	conversationReadCache.mu.Lock()
	n0 := len(conversationReadCache.entries)
	hasTimer := conversationReadCache.timer != nil
	conversationReadCache.mu.Unlock()
	if n0 != 1 || !hasTimer {
		t.Fatalf("expected 1 cached entry and armed one-shot timer, got entries=%d timer=%v", n0, hasTimer)
	}
	eventually(t, "idle cache eviction", 2*time.Second, func() bool {
		conversationReadCache.mu.Lock()
		defer conversationReadCache.mu.Unlock()
		return len(conversationReadCache.entries) == 0 && conversationReadCache.totalBytes == 0 && conversationReadCache.timer == nil
	})
}
