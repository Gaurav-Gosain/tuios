package logingroups

import (
	"slices"
	"testing"
)

func TestStatusGroups(t *testing.T) {
	status := []byte("Name:\tbash\nUid:\t1000\t1000\t1000\t1000\nGroups:\t1000 1001 \nNSpid:\t1\n")
	got, ok := statusGroups(status)
	if !ok || !slices.Equal(got, []int{1000, 1001}) {
		t.Fatalf("statusGroups = %v, %v", got, ok)
	}
	if got, ok := statusGroups([]byte("Groups:\t\n")); !ok || len(got) != 0 {
		t.Fatalf("empty Groups line = %v, %v", got, ok)
	}
	if _, ok := statusGroups([]byte("Name:\tx\n")); ok {
		t.Fatal("a status with no Groups line reported ok")
	}
}
