package logingroups

import (
	"slices"
	"testing"
)

func TestDiff(t *testing.T) {
	got := Diff([]int{1000, 998}, []string{"1000", "998", "962", "x", "962", "984"})
	if want := []int{962, 984}; !slices.Equal(got, want) {
		t.Fatalf("Diff = %v, want %v", got, want)
	}
	if got := Diff([]int{1, 2}, []string{"2", "1"}); got != nil {
		t.Fatalf("Diff with nothing new = %v, want nil", got)
	}
}
