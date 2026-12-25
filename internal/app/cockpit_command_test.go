package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/session"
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
		lines := m.ckToolCard(l, threadEntry{Tool: "exec_command", Target: s}, "", 22, true, false)
		var got strings.Builder
		if len(lines) < 3 {
			t.Fatalf("missing command rows for %q", s)
		}
		// Skip the header and the last row ("No output.").
		for _, ln := range lines[1 : len(lines)-1] {
			got.WriteString(ckSegsText(ln.segs)[2:])
		}
		if got.String() != strings.ReplaceAll(s, "\n", "") {
			t.Fatalf("wrapped %q as %q", s, got.String())
		}
	}
	if got := drawn(m); !strings.Contains(got, "rm -rf build/") {
		t.Fatalf("lost risky command: %s", got)
	}
}

const nestedCommand = "python3 - <<'PY'\nfrom pathlib import Path\nfiles = sorted(Path('.').glob('*.go'))\nif files:\n\tfor path in files:\n\t\tprint(path)\nPY"

func TestCockpitCommandIndent(t *testing.T) {
	m, _ := approvalsOS(t, riskyHeld())
	l := m.cockpitLook()
	for _, cmd := range []string{
		nestedCommand,
		"  cat <<'JSON'\n{\n  \"port\": 8080,\n  \"name\": \"one   two\"\n}\nJSON",
		"cat <<'E'\n   one   two  \n\n\n  three\nE",
	} {
		want := strings.ReplaceAll(cmd, "\t", "        ")
		for _, width := range []int{80, 200} {
			lines := m.ckToolCard(l, threadEntry{ID: "step", Tool: "Bash", Target: cmd}, "", width, true, false)
			for i, row := range strings.Split(want, "\n") {
				prefix := "  "
				if i == 0 {
					prefix = "$ "
				}
				if i+1 >= len(lines) || ckSegsText(lines[i+1].segs) != prefix+row {
					t.Fatalf("column count %d, command row %d: want %q, got %v", width, i, prefix+row, lines)
				}
			}
		}
	}
}

func TestCockpitCommandApprovalIndent(t *testing.T) {
	it := heldApproval("1", "")
	it.Summary = "approve Bash: " + strings.Join(strings.Fields(nestedCommand), " ")
	m, _ := approvalsOS(t, it)
	if got := drawn(m); strings.Contains(got, "if files: for") || !strings.Contains(got, "Open the pane") {
		t.Fatalf("showed a flattened command without the pane prompt: %s", got)
	}
	m.Inbox.approvals.question = inboxQuestionView{itemID: it.ID, summary: it.Summary, peek: &session.PromptPeek{Found: true, Lines: strings.Split(nestedCommand, "\n")}}
	m.cockpitTouch()
	for _, width := range []int{80, 200} {
		m.Width = width
		got := drawn(m)
		for _, row := range []string{"if files:", "        for path in files:", "                print(path)"} {
			if !strings.Contains(got, row) {
				t.Fatalf("missing %q at %d: %s", row, width, got)
			}
		}
	}
}
