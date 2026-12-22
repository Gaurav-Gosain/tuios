package harness

import "testing"

func TestLaunchRejectsInvalidOverrides(t *testing.T) {
	for _, l := range []Launch{
		{EffortKey: "effort"},
		{EffortFlag: "-c", Efforts: []string{"low"}, EffortKey: "key=value"},
		{PermissionFlag: "--mode", Permissions: []string{"plan"}, PermissionFlags: map[string]string{"other": "--policy"}},
		{PermissionFlag: "--mode", Permissions: []string{"plan"}, PermissionFlags: map[string]string{"plan": "--policy extra"}},
	} {
		if err := l.normalize(); err == nil {
			t.Errorf("accepted invalid launch %+v", l)
		}
	}
}
