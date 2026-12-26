package session

import (
	"errors"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

func TestRelayLossNote(t *testing.T) {
	closed := errors.New("trp: closed")
	cases := []struct {
		name       string
		err        error
		clientLeft bool
		want       string
	}{
		{"clean end", nil, false, ""},
		{"client hung up first", closed, true, ""},
		{"host side ended", closed, false, "lost its connection"},
		{"stalled reader", federation.ErrStreamStalled, true, "stopped reading"},
	}
	for _, c := range cases {
		got := relayLossNote("c1", c.err, c.clientLeft)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: note %q, want one with %q", c.name, got, c.want)
		}
	}
}

func TestHostConnectionSuggestsStartOnlyForAStoppedDaemon(t *testing.T) {
	for _, status := range []federation.Status{federation.StatusNoDaemon, federation.StatusUnreachable} {
		got := hostConnectionError("lab", &federation.UnreachableError{Host: "lab", Status: status})
		want := "tuios hosts"
		if status == federation.StatusNoDaemon {
			want = "tuios hosts test lab --start"
		}
		if got.Code != ErrVerbHostUnreachable || got.Hint == nil || got.Hint.Command != want {
			t.Errorf("%s: got %v, hint %+v, want %q", status, got, got.Hint, want)
		}
	}
}
