package main

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHostListFitsTheTerminal(t *testing.T) {
	raw := []byte(`{"hosts":[{"host":"buildbox","addr":"me@buildbox.lan","status":"up","daemon_version":"dev","protocol":1,"sessions":3,"cores":16,"load1":10.16,"rtt_ms":9,"last_ok":1},{"host":"pi","addr":"pi@10.0.0.7","transport":"trp","status":"down","cores":4,"load1":0.5,"last_ok":1}],"total":2}`)
	for _, width := range []int{40, 60, 74, 100, 160} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			var b bytes.Buffer
			if err := printHostList(&b, raw, width); err != nil {
				t.Fatal(err)
			}
			table := tableLines(b.String())
			if len(table) != 6 {
				t.Fatalf("the table has %d lines, want 6 (no row wraps):\n%s", len(table), b.String())
			}
			for _, line := range table {
				if w := ansi.StringWidth(line); w > width {
					t.Fatalf("a line is %d cells wide in a %d-cell terminal:\n%s", w, width, b.String())
				}
			}
			if width >= 60 {
				for line := range strings.SplitSeq(strings.TrimSuffix(b.String(), "\n"), "\n") {
					if w := ansi.StringWidth(line); w > width {
						t.Fatalf("a line under the table is %d cells wide in a %d-cell terminal: %q", w, width, line)
					}
				}
			}
			for i, host := range []string{"buildbox", "pi"} {
				row := ansi.Strip(table[3+i])
				if !strings.Contains(row, host) || !strings.Contains(row, []string{"up", "down"}[i]) {
					t.Fatalf("row %d lost the host or its status: %q", i, row)
				}
			}
		})
	}

	var b bytes.Buffer
	if err := printHostList(&b, raw, 0); err != nil {
		t.Fatal(err)
	}
	head := ansi.Strip(tableLines(b.String())[1])
	for _, col := range hostHeaders {
		if !strings.Contains(head, col) {
			t.Fatalf("output with no width dropped %s: %q", col, head)
		}
	}
	if !strings.Contains(b.String(), "10.16 on 16 cores, 9 ms") {
		t.Fatalf("output with no width shortened the load:\n%s", b.String())
	}
}

func tableLines(out string) []string {
	var lines []string
	for line := range strings.SplitSeq(out, "\n") {
		if line == "" {
			break
		}
		lines = append(lines, line)
	}
	return lines
}
