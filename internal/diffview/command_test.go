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
		spans := CommandSpans(source)
		for _, sp := range spans {
			out.WriteString(source[sp.Start:sp.End])
		}
		if out.String() != source {
			t.Fatalf("colored %q as %q", source, out.String())
		}
		shown := ExpandTabs(source, spans)
		out.Reset()
		for _, sp := range spans {
			out.WriteString(shown[sp.Start:sp.End])
		}
		if out.String() != shown {
			t.Fatalf("expanded %q as %q", shown, out.String())
		}
	}
}

func TestCommandTabs(t *testing.T) {
	const text = "python3 - <<-'PY'\nif True:\n\tfor i in range(2):\n\t\tprint(i)\n\tPY\necho\tok"
	spans := CommandSpans(text)
	shown := ExpandTabs(text, spans)
	const want = "python3 - <<-'PY'\nif True:\n        for i in range(2):\n                print(i)\n        PY\necho    ok"
	var got strings.Builder
	for _, sp := range spans {
		got.WriteString(shown[sp.Start:sp.End])
	}
	if shown != want || got.String() != want {
		t.Fatalf("display %q, spans %q", shown, got.String())
	}
}
