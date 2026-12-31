package config

import "testing"

func TestAppendDottedPreference(t *testing.T) {
	for _, tc := range []struct {
		src        string
		path       []string
		add, value string
	}{
		{"appearance.animations_enabled=false # keep\n", []string{"appearance", "motion"}, "appearance.motion", MotionBasic},
		{"[appearance]\nsidebar.width = 34 # keep\n", []string{"appearance", "sidebar", "position"}, "sidebar.position", "left"},
	} {
		change := configChange{path: tc.path, value: tc.value}
		got, err := editMain([]byte(tc.src), []configChange{change}, "config.toml")
		if err != nil {
			t.Fatal(err)
		}
		want := tc.src + tc.add + " = \"" + tc.value + "\"\n"
		if string(got) != want {
			t.Errorf("adding %s rewrote the file: got %d bytes, want %d", tc.add, len(got), len(want))
		}
	}
}
