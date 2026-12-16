package timemarks

import (
	"strings"
	"testing"
)

func TestLabelsCommandFinishesAfterAgentTurn(t *testing.T) {
	exit := 0
	const t0 = int64(1_700_000_000_000)
	marks := []Mark{
		{Type: "A", Row: 0, At: t0},
		{Type: "C", Row: 0, At: t0 + 1000},
		{Type: "P", Row: 3, At: t0 + 2000},
		{Type: "S", Row: 8, At: t0 + 5000},
		{Type: "P", Row: 10, At: t0 + 6000},
		{Type: "S", Row: 14, At: t0 + 7000},
		{Type: "D", Row: 16, At: t0 + 9000, Exit: &exit},
	}
	got := Labels(marks, 0)
	if len(got) != 5 {
		t.Fatalf("got %d labels, want 5: %+v", len(got), got)
	}
	want := Clock(t0+1000) + " · 8.0s · exit 0"
	if got[0].Row != 0 || got[0].Text != want {
		t.Fatalf("command label = %+v, want row 0 %q", got[0], want)
	}
	for _, l := range got[1:] {
		if strings.Contains(l.Text, "running") || strings.Contains(l.Text, "exit") {
			t.Fatalf("agent label changed by the command: %+v", l)
		}
	}
}

func TestLabelsCommandWithoutAgentTurn(t *testing.T) {
	exit := 2
	const t0 = int64(1_700_000_000_000)
	got := Labels([]Mark{
		{Type: "A", Row: 4, At: t0},
		{Type: "C", Row: 4, At: t0 + 500},
		{Type: "D", Row: 6, At: t0 + 2500, Exit: &exit},
		{Type: "A", Row: 7, At: t0 + 3000},
		{Type: "C", Row: 7, At: t0 + 3100},
	}, 1)
	want := []string{Clock(t0+500) + " · 2.0s · exit 2", Clock(t0+3100) + " · running"}
	if len(got) != 2 || got[0].Text != want[0] || got[1].Text != want[1] || got[0].Row != 5 || got[1].Row != 8 {
		t.Fatalf("got %+v, want %q", got, want)
	}
}
