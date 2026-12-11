package federation

import (
	"slices"
	"strings"
	"testing"
)

func TestBoundedGroupsKeepsPlainNames(t *testing.T) {
	in := []string{"docker", "", "bad name", "\x1b[31mred", strings.Repeat("a", maxGroupNameLength+1), "video_2.x-y"}
	got := boundedGroups(in)
	if want := []string{"docker", "video_2.x-y"}; !slices.Equal(got, want) {
		t.Fatalf("boundedGroups = %q, want %q", got, want)
	}
	many := make([]string, maxGroupsMissing+5)
	for i := range many {
		many[i] = "g"
	}
	if n := len(boundedGroups(many)); n != maxGroupsMissing {
		t.Fatalf("boundedGroups kept %d names, want %d", n, maxGroupsMissing)
	}
}
