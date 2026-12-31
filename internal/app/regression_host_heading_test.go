package app

import "testing"

func TestHostPickerSkipsSection(t *testing.T) {
	m := &OS{HostPickerPurpose: HostPickerFilesSide}
	m.HostPickerItems = []HostPickerItem{{Label: "local", Up: true}, {Label: "Add with ssh", Section: true}, {Label: "build", Add: true, Up: true}}
	p := hostPicker()
	p.move(m, 1)
	if m.hostList.Cursor != 2 {
		t.Fatal("Down must select the first machine after the heading.")
	}
	p.hover(m, 1)
	if m.hostList.Cursor != 2 {
		t.Fatal("The pointer selected the heading.")
	}
	p.wheel(m, true)
	if m.hostList.Cursor != 0 {
		t.Fatal("The wheel must skip the heading.")
	}
}
