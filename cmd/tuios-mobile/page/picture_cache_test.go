package page

import (
	"context"
	"strconv"
	"testing"
)

func TestDocumentReleasesOldPictures(t *testing.T) {
	calls := 0
	v := &view{slots: make(chan struct{}, loadsAtOnce), data: map[string][]byte{}, Options: &Options{Load: func(_ context.Context, src string) ([]byte, error) {
		calls++
		if src == "large" {
			return make([]byte, 9<<20), nil
		}
		return make([]byte, 128<<10), nil
	}}}
	read := func(src string) {
		t.Helper()
		if b, err := v.read(t.Context(), &picture{}, src); err != nil || len(b) == 0 {
			t.Fatalf("Cannot read %s. Error %v", src, err)
		}
	}
	for i := range 100 {
		read(strconv.Itoa(i))
	}
	read("99")
	if calls != 100 {
		t.Error("The last picture did not stay in the cache.")
	}
	read("large")
	total := 0
	for _, b := range v.data {
		total += len(b)
	}
	if total > 8<<20 {
		t.Errorf("The page kept %d bytes of picture data.", total)
	}
}
