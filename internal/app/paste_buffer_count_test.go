package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestAppendCountMatchesBufferGrowth(t *testing.T) {
	m := &OS{Settings: config.DefaultSettings(), RemoteClient: true}
	m.SaveToPasteBuffers("a")
	if writes := clipboardWrites(m.AppendToNewestBuffer("界e\u0301", true)); len(writes) != 1 || writes[0] != "a\n界e\u0301" {
		t.Fatalf("appended buffer = %+q", writes)
	}
	buffers := m.localBuffers().List(nil)
	if len(buffers) != 1 || buffers[0].Data != "a\n界e\u0301" {
		t.Fatalf("saved buffers = %+v", buffers)
	}
	if got := lastNotificationText(t, m); got != "Added 4 chars to buffer "+buffers[0].Name+"." {
		t.Errorf("append notice = %q", got)
	}
}
