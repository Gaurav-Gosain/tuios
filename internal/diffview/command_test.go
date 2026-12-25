package diffview

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func TestCommandSpansPreserveBytes(t *testing.T) {
	r := rand.New(rand.NewPCG(13, 29))
	for i := range 1000 {
		buf := make([]byte, r.IntN(256))
		for j := range buf {
			buf[j] = byte(r.Uint32())
		}
		source := []string{"", "python3 - <<'PY'\n", "cat <<JSON␊", "bash -c '", "sudo rm -rf -- ", "cat <<E "}[i%6] + string(buf) + " E"
		var out strings.Builder
		for _, sp := range CommandSpans(source) {
			out.WriteString(source[sp.Start:sp.End])
		}
		if out.String() != source {
			t.Fatalf("colored %q as %q", source, out.String())
		}
	}
}
