package errfmt

import (
	"errors"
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
}
