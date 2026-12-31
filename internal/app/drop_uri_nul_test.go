package app

import "testing"

func TestDropRejectsDecodedNUL(t *testing.T) {
	if p, ok := parseDroppedPaths("file:///tmp/a%00b"); ok {
		t.Errorf("accepted unusable filename %q", p)
	}
}
