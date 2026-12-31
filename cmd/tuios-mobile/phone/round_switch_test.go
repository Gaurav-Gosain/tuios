package phone_test

import "testing"

func TestCopySwitchAfterResize(t *testing.T) {
	r := openNew(t, aTablet)
	r.shows("web")
	r.tap(newField)
	r.Type("Check the tests")
	r.Resize(512, 768)
	r.settle()
	b := r.starts("Work on a copy")
	if b.Bounds.H < b.UnclippedBounds.H-1 || b.Bounds.Y+b.Bounds.H > r.box("Start").Y-8 {
		t.Errorf("Copy switch %v, visible %v, Start %v", b.UnclippedBounds, b.Bounds, r.box("Start"))
	}
	r.tap("Work on a copy")
	r.sees("Your files in web stay as they are")
}
