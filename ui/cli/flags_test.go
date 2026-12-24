package cli

import (
	"io"
	"slices"
	"testing"
)

func TestFlagsMayFollowTheFile(t *testing.T) {
	for _, args := range [][]string{{"a.tml", "--theme", "day"}, {"--theme", "day", "a.tml"}} {
		fs := newFlags("edit", "", "", IO{Err: io.Discard})
		theme := fs.String("theme", "", "")
		if files, _, ok := fs.parseFiles(args); !ok || !slices.Equal(files, []string{"a.tml"}) || *theme != "day" {
			t.Errorf("%v gives %v and %q", args, files, *theme)
		}
	}
}
