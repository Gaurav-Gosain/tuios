package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/voice"
)

func TestEdits(t *testing.T) {
	for _, tc := range []struct {
		want, got string
		n         int
	}{
		{"Open main.go and check the goroutine.", "OpenMain.go and check the go routine.", 4},
		{"Run git rebase", "run GitRebase.", 2},
		{"A\nB", "a new line b", 2},
		{"use --force", "use force", 1},
		{"one two", "", 2},
		{"", "one", 1},
	} {
		if got := edits(words(tc.want), words(tc.got)); got != tc.n {
			t.Errorf("%q -> %q: %d", tc.want, tc.got, got)
		}
	}
}

func BenchmarkRecordings(b *testing.B) {
	dir := os.Getenv("WORD_BENCH")
	if dir == "" {
		b.Skip("Set WORD_BENCH to the folder with the results.")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.asr"))
	if err != nil || len(files) == 0 {
		b.Fatal("No results in the folder. Run wordbench first.")
	}
	var inputs []string
	for _, file := range files {
		var data struct{ Base string }
		read(file, &data)
		inputs = append(inputs, data.Base)
	}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		voice.NewVocabulary(project...).Correct(inputs[i%len(inputs)], false)
		i++
	}
}
