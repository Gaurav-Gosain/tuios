package scrollback

import (
	"slices"
	"testing"
	"unicode/utf8"
)

// TestListFollowsTheSearchAndTheMode: the rows that the list keeps are those
// of a new browser after each search key and each change of mode, and a draw
// that changes nothing measures no row again.
func TestListFollowsTheSearchAndTheMode(t *testing.T) {
	blocks := []CommandBlock{
		{Command: "cat a.json", Output: "{\"a\": [1,\n2]}\n./cmd/x.go:3"},
		{Command: "for i in 1 2\ndo echo $i; done", Output: "1\n2"},
		{Command: "ls /usr/share", Output: "[3, 4]\n/usr/share/doc"},
	}
	b := NewBrowser(blocks)
	measured := 0
	width := func(s string) int { measured++; return utf8.RuneCountInString(s) }
	steps := []struct {
		do   func()
		want []string
	}{
		{func() {}, []string{"cat a.json", "for i in 1 2 do echo $i; done", "ls /usr/share"}},
		{func() { b.SearchPaste("s") }, []string{"cat a.json", "ls /usr/share"}},
		{func() { b.CycleMode() }, nil},
		{func() { b.SearchKey("backspace", "") }, []string{"object: {\"a\": [1,", "array: [3, 4]"}},
		{func() { b.SetMode(ModePaths) }, []string{"./cmd/x.go:3", "/usr/share/doc"}},
		{func() { b.SearchPaste("doc") }, []string{"/usr/share/doc"}},
		{func() { b.SetMode(ModeCommands) }, []string{"ls /usr/share"}},
	}
	for i, s := range steps {
		s.do()
		rows, widest := b.List(width)
		if !slices.Equal(rows, s.want) {
			t.Fatalf("step %d lists %q, want %q", i, rows, s.want)
		}
		want := 0
		for _, row := range s.want {
			want = max(want, utf8.RuneCountInString(row))
		}
		if widest != want {
			t.Fatalf("step %d is %d wide, want %d", i, widest, want)
		}
		measured = 0
		b.Next()
		if again, w := b.List(width); measured != 0 || w != widest || !slices.Equal(again, rows) {
			t.Fatalf("step %d measured %d rows again", i, measured)
		}
	}
}
