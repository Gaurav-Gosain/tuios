package errfmt

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
)

func TestFixedArity(t *testing.T) {
	first, second := errors.New("first"), errors.New("second")
	for _, pair := range [][2]error{
		{Errorf1("%w", first), Errorf("%w", first)},
		{Errorf2("%q: %w", "a", first), Errorf("%q: %w", "a", first)},
		{Errorf3("%[3]w %[1]d %[2]w", 3, first, second), Errorf("%[3]w %[1]d %[2]w", 3, first, second)},
		{Errorf4("%*.*s %v", 6, 4, "abcdef", nil), Errorf("%*.*s %v", 6, 4, "abcdef", nil)},
	} {
		got, want := pair[0], pair[1]
		if got.Error() != want.Error() || errors.Is(got, first) != errors.Is(want, first) || errors.Is(got, second) != errors.Is(want, second) {
			t.Errorf("got %v, want %v with the same wrapped errors", got, want)
		}
	}
	for _, pair := range [][2]string{
		{Sprintf1("%d", 7), fmt.Sprintf("%d", 7)},
		{Sprintf2("%q=%d", "k", 2), fmt.Sprintf("%q=%d", "k", 2)},
		{Sprintf3("%s:%d:%v", "a", 1, true), fmt.Sprintf("%s:%d:%v", "a", 1, true)},
		{Sprintf4("%*.*s %v", 6, 4, "abcdef", nil), fmt.Sprintf("%*.*s %v", 6, 4, "abcdef", nil)},
	} {
		if pair[0] != pair[1] {
			t.Errorf("Sprintf got %q, want %q", pair[0], pair[1])
		}
	}
	var gotBuf, wantBuf bytes.Buffer
	_, _ = Fprintf1(&gotBuf, "%d|", 7)
	_, _ = fmt.Fprintf(&wantBuf, "%d|", 7)
	_, _ = Fprintf2(&gotBuf, "%s=%d|", "k", 2)
	_, _ = fmt.Fprintf(&wantBuf, "%s=%d|", "k", 2)
	_, _ = Fprintf3(&gotBuf, "%s:%d:%v|", "a", 1, true)
	_, _ = fmt.Fprintf(&wantBuf, "%s:%d:%v|", "a", 1, true)
	_, _ = Fprintf4(&gotBuf, "%*.*s %v", 6, 4, "abcdef", nil)
	_, _ = fmt.Fprintf(&wantBuf, "%*.*s %v", 6, 4, "abcdef", nil)
	if gotBuf.String() != wantBuf.String() {
		t.Errorf("Fprintf got %q, want %q", gotBuf.String(), wantBuf.String())
	}
}
