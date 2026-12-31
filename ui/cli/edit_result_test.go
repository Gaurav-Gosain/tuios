package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestUnsavedExit(t *testing.T) {
	var out bytes.Buffer
	code := editResult(IO{Err: &out}, &appFile{path: "shop.tml", last: []byte("old")}, false, "Another program changed this file.")
	if code == OK || !strings.Contains(out.String(), "not saved") || strings.Contains(out.String(), "Your app is saved") {
		t.Fatalf("%d %s", code, out.String())
	}
}
