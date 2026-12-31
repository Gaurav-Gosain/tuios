package session

import (
	"strings"
	"testing"
)

func TestCaptureTailKeepsLineEndings(t *testing.T) {
	for _, body := range []string{"", " ", "one", "\none", "one\n\ntwo", "one\r\ntwo\t", "猫\n\xff"} {
		for _, suffix := range []string{"", "\n", "\n\n", "\n \t", "\n\u00a0\n", "  \n \r\n"} {
			content := body + suffix
			rows := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
			for len(rows) > 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
				rows = rows[:len(rows)-1]
			}
			if got := captureLineCount(content); got != len(rows) {
				t.Errorf("count for %q = %d, want %d", content, got, len(rows))
			}
			for n := 1; n <= len(rows)+1; n++ {
				want := strings.Join(rows[max(0, len(rows)-n):], "\n")
				if want != "" && strings.HasSuffix(content, "\n") {
					want += "\n"
				}
				if got := sliceCaptureLines(content, 0, 0, n); got != want {
					t.Errorf("last %d of %q = %q, want %q", n, content, got, want)
				}
			}
		}
	}
}

func TestCaptureTailAvoidsCopyingHistory(t *testing.T) {
	content := strings.Repeat("row\n", 10000) + "  \n"
	allocs := testing.AllocsPerRun(10, func() {
		if captureLineCount(content) != 10000 || len(sliceCaptureLines(content, 0, 0, 10001)) != 40000 {
			t.Fatal("wrong history size")
		}
	})
	if allocs != 0 {
		t.Fatalf("counting and selecting the history made %.0f allocations", allocs)
	}
}

func BenchmarkCaptureTail100K(b *testing.B) {
	content := strings.Repeat("row000000 abcdefghijklmnopqrstuvwxy\n", 100000) + "RUN> \n\n"
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if captureLineCount(content) != 100001 || len(sliceCaptureLines(content, 0, 0, 100100)) != len(content)-1 {
			b.Fatal("wrong history size")
		}
	}
}
