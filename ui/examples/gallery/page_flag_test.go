package main

import (
	"strings"
	"testing"
	"tuios.dev/ui/examples/gallery/app"
)

func TestGalleryPageFlag(t *testing.T) {
	for _, name := range append(app.PageNames(), "") {
		if err := validatePage(name); err != nil {
			t.Errorf("page %q failed with %v", name, err)
		}
	}
	err := validatePage("fomrs")
	if err == nil || !strings.Contains(err.Error(), "fomrs") || !strings.Contains(err.Error(), "forms") {
		t.Errorf("unknown page returned %v", err)
	}
}
