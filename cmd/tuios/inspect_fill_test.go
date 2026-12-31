package main

import "testing"

func TestInspectRequiresTextBeforeEditing(t *testing.T) {
	cmd := newInspectActCommand(&inspectFlags{})
	for _, action := range []string{"type", "fill"} {
		if cmd.Args(cmd, []string{"name", action}) == nil {
			t.Errorf("The command accepted %s without a value.", action)
		}
		for _, text := range []string{"", "Ada"} {
			if err := cmd.Args(cmd, []string{"name", action, text}); err != nil {
				t.Errorf("The command refused %s with %q. Got %v.", action, text, err)
			}
		}
	}
	if err := cmd.Args(cmd, []string{"pick", "press"}); err != nil {
		t.Fatal(err)
	}
}
