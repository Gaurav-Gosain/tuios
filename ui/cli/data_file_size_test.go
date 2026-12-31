package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"tuios.dev/tml/rows"
)

func TestDataFileRejectsPartialNumbers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "score.json")
	for _, n := range []int{rows.MaxBytes, rows.MaxBytes + 1, rows.MaxBytes + 2} {
		src := append(bytes.Repeat([]byte(" "), n-2), '1', '2')
		if err := os.WriteFile(path, src, 0600); err != nil {
			t.Fatal(err)
		}
		data, err := readRows(path)
		if n > rows.MaxBytes {
			if err == nil || data != nil {
				t.Fatalf("The reader returned %d bytes of a file with %d bytes.", len(data), n)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		got, err := readOutput(data, "json")
		if err != nil || got != float64(12) {
			t.Fatalf("The reader changed 12 to %v. Error %v.", got, err)
		}
	}
}
