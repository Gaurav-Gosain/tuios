package settings

import "testing"

func TestCompactShellLabel(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	r := setup(t, "shell")
	r.tt.Resize(480, 320)
	r.tt.Frame()
	b, ok := r.tt.Find("If empty, guios uses your login shell, /bin/sh.")
	if !ok || b.W < 110 {
		t.Fatalf("shell detail %v found=%v", b, ok)
	}
}
