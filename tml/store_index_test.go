package tml

import "testing"

func TestSetAtReplacesArrayElement(t *testing.T) {
	s, err := NewStore(map[string]any{"flags": []any{false, false}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/flags/0", "/flags/0", "/flags/2"} {
		if _, err := s.SetAt(path, true); err != nil {
			t.Fatal(err)
		}
	}
	got := s.Get("/flags").([]any)
	if len(got) != 3 || got[0] != true || got[1] != false || got[2] != true {
		t.Fatal(got)
	}
}
