package behavior

import (
	"strings"
	"testing"
)

func TestCleanDropsAChipRuneInsideACluster(t *testing.T) {
	for _, before := range []string{"\u0600", "\u0d4e", "a\u0600"} {
		for _, r := range []rune{chipBase, chipBase + 5, chipBase + chipMax - 1} {
			if got := Clean(before+string(r)+"b", false); got != before+"b" {
				t.Errorf("Clean(%q) = %q, want %q", before+string(r)+"b", got, before+"b")
			}
		}
	}
}

func TestAPastedChipRuneNamesNoChip(t *testing.T) {
	long := strings.Repeat("line\n", 5)
	forged := func(n int) string { return "\u0600" + string(rune(chipBase+n)) }

	t.Run("past the chips", func(t *testing.T) {
		e := TextEdit{ChipLines: 2}
		e.Paste(forged(5))
		e.Paste(long)
		e.Key("x", "x")
		if got, want := e.Value(), "\u0600"+long+"x"; got != want {
			t.Fatalf("value %q, want %q", got, want)
		}
	})
	t.Run("a deleted chip", func(t *testing.T) {
		e := TextEdit{ChipLines: 2}
		e.Paste(long)
		e.Key("backspace", "")
		e.Paste(forged(0))
		if got := e.Value(); got != "\u0600" {
			t.Fatalf("the deleted paste is back: %q", got)
		}
	})
	t.Run("over the limit", func(t *testing.T) {
		e := TextEdit{ChipLines: 2, MaxBytes: 256}
		e.Paste(strings.Repeat("line\n", 20))
		e.Paste(strings.Repeat(forged(0), 10))
		if got := len(e.Value()); got > e.MaxBytes {
			t.Fatalf("value is %d bytes, over the limit of %d", got, e.MaxBytes)
		}
	})
	t.Run("strip invisible", func(t *testing.T) {
		e := TextEdit{}
		e.SetValue(forged(5) + "\u200b")
		if n := e.StripInvisible(); n != 1 || e.Value() != "\u0600" {
			t.Fatalf("removed %d, value %q", n, e.Value())
		}
	})
	t.Run("expand with no chips", func(t *testing.T) {
		e := TextEdit{}
		e.Paste(forged(5))
		e.Key("ctrl+e", "")
		if got := e.Value(); got != "\u0600" {
			t.Fatalf("value %q", got)
		}
	})
}
