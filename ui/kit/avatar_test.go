package kit

import "testing"

func TestInitials(t *testing.T) {
	for in, want := range map[string]string{
		"Ada Lovelace": "AL", "grace-hopper": "GH", "linus": "LI", "x": "X ", "": "? ", "  ": "? ",
	} {
		if got := Initials(in); got != want {
			t.Errorf("Initials(%q) = %q, want %q", in, got, want)
		}
	}
}
