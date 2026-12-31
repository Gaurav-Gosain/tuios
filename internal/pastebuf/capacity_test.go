package pastebuf

import (
	"errors"
	"slices"
	"testing"
)

func TestAutomaticCopyMustFitBesideNamedBuffers(t *testing.T) {
	s := New(3, 8)
	if _, err := s.Set("pinned", "12345", false, Owner{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add("A", Owner{}); err != nil {
		t.Fatal(err)
	}
	old := s.List(nil)
	b, err := s.Add("four", Owner{})
	if !errors.Is(err, ErrTooLarge) || !slices.Equal(s.List(nil), old) {
		t.Fatalf("copy returned %q with error %v, stored %+v", b.Data, err, s.List(nil))
	}
	b, err = s.Add("abc", Owner{})
	if err != nil || !b.Automatic || b.Data != "abc" {
		t.Fatalf("exact fit = %+v, error = %v", b, err)
	}
	got := s.List(nil)
	if len(got) != 2 || got[0] != b || got[1] != old[1] {
		t.Fatalf("exact fit left %+v", got)
	}
}
