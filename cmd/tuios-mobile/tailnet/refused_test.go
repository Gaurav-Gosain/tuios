package tailnet

import (
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/tailnet/tailtest"
)

// TestARefusedSignIn: the node says why Tailscale refused the sign-in, and
// another try after that works.
func TestARefusedSignIn(t *testing.T) {
	c := tailtest.Control(t)
	c.RequireAuthKey = "another way in"
	n := device(t, c, filepath.Join(t.TempDir(), "tailnet"))
	if err := n.SignIn(); err != nil {
		t.Fatal(err)
	}
	st := until(t, n, "refused", func(st Status) bool { return st.Problem != "" })
	if st.Phase != SignIn || st.URL != "" {
		t.Errorf("refused: %+v", st)
	}
	t.Logf("it says %q", st.Problem)
	c.RequireAuthKey = ""
	if err := n.SignIn(); err != nil {
		t.Fatal(err)
	}
	until(t, n, "signed in", on)
}
