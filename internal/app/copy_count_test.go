package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestCopyCountMatchesSavedText(t *testing.T) {
	m := &OS{Settings: config.DefaultSettings(), RemoteClient: true}
	const text = "界e\u0301\n"
	if writes := clipboardWrites(m.CopyToClipboard(text)); len(writes) != 1 || writes[0] != text {
		t.Fatalf("copy produced %+q", writes)
	}
	if got := lastNotificationText(t, m); got != "Copied 4 chars" {
		t.Errorf("copy notice = %q", got)
	}
	m.MultiCopy = &MultiCopy{Format: config.MultiCopyFormatPlain}
	panes := []MultiCopyPane{{Lines: []string{"界", ""}}, {Lines: []string{"e\u0301"}}}
	if writes := clipboardWrites(m.YankMultiCopy(panes, 0)); len(writes) != 1 || writes[0] != "界\n\ne\u0301\n" {
		t.Fatalf("two panes produced %+q", writes)
	}
	if got := lastNotificationText(t, m); got != "Copied 2 panes as plain (6 characters)." {
		t.Errorf("notice for two panes = %q", got)
	}
}
