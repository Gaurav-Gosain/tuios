package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestCockpitCommandColors(t *testing.T) {
	m, _ := approvalsOS(t, riskyHeld())
	l := m.cockpitLook()
	for _, depth := range []chromekit.Depth{chromekit.DepthTrueColor, chromekit.Depth16} {
		l.pal.Depth = depth
		const cmd = "python3 - <<'PY'\nprint(123)\nPY"
		en := threadEntry{ID: "step", Tool: "Bash", Target: cmd, Status: transcriptview.StatusDeclined}
		lines := m.ckToolCard(l, en, "Declined", 80, true, false)
		if len(lines) < 4 {
			t.Fatal("missing command")
		}
		for i, line := range []string{"$ python3 - <<'PY'", "  print(123)", "  PY"} {
			if got := ckSegsText(lines[i+1].segs); got != line {
				t.Errorf("got %q, want %q", got, line)
			}
		}
		if diffview.Enabled && (len(lines[0].segs) <= 3 || len(lines[2].segs) < 2) {
			t.Error("missing syntax colors")
		}
		for _, line := range lines[:4] {
			for _, seg := range line.segs {
				if seg.bg != nil || seg.attrs != 0 && seg.t != "Bash" {
					t.Errorf("unexpected style for %q", seg.t)
				}
			}
		}
	}
}

func TestCockpitCommandWrap(t *testing.T) {
	m, _ := approvalsOS(t, riskyHeld())
	l := m.cockpitLook()
	for _, s := range []string{"sudo rm -rf -- 'build dir'", "cat <<JSON\n{\"key\": \"日本語\"}\nJSON", "printf 'a   b' && echo done"} {
		colors := commandColors("exec_command", s)
		for _, row := range threadWrap(s, 12) {
			if got := ckSegsText(colors.row(&l, row, l.pal.Fg)); got != row {
				t.Fatalf("got %q, want %q", got, row)
			}
		}
	}
	if got := drawn(m); !strings.Contains(got, "rm -rf build/") {
		t.Fatalf("lost risky command: %s", got)
	}
}
