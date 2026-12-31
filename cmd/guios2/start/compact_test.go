package start

import "testing"

func TestStartButtonsFitShortNarrowStage(t *testing.T) {
	r := setup(t)
	r.tt.Resize(260, 250)
	r.tt.Frame()
	for _, label := range []string{"New session", "Connect to a machine"} {
		b, ok := r.tt.Find(label)
		if !ok || b.X < 0 || b.Y < 0 || b.X+b.W > 260 || b.Y+b.H > 250 {
			t.Errorf("%s outside stage: %v", label, b)
		}
	}
}
