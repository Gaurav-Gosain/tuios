package session

import (
	"bytes"
	"testing"
)

func FuzzSendKeysText(f *testing.F) {
	for _, s := range []string{"ctrl+a,Alt+Left", "a 界 Enter", "\\e[1;2A", "^[", "C-x S-Tab", "Prefix", "super+a", "\\x41", "F12,Comma"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 2048 {
			return
		}
		once, err := parseSendKeys(s, 1)
		if err != nil {
			return
		}
		triple, err := parseSendKeys(s, 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []paneKeyModes{{}, {appCursor: true, kittyFlags: 1}, {modifyOtherKeys: 2}} {
			a, e1 := sendKeysBytes(once, mode)
			b, e3 := sendKeysBytes(triple, mode)
			if (e1 == nil) != (e3 == nil) || e1 == nil && !bytes.Equal(bytes.Repeat(a, 3), b) {
				t.Fatalf("repeat changed encoding for %q in %+v", s, mode)
			}
		}
	})
}
