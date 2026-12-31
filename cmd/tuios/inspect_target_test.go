package main

import "testing"

func TestInspectUsesOneLocalTarget(t *testing.T) {
	for _, tc := range []struct{ session, window, wantSession, wantWindow string }{
		{"", "local:work:form", "work", "form"},
		{"local:work", "local:work:form", "work", "form"},
		{"work", "form", "work", "form"},
		{"local:work", "", "work", ""},
		{"", "local::a:b:c", "", "a:b:c"},
	} {
		name, win, err := inspectTarget(inspectFlags{session: tc.session, window: tc.window})
		if err != nil || name != tc.wantSession || win != tc.wantWindow {
			t.Errorf("For %+v the command chose %q and %q. Error %v.", tc, name, win, err)
		}
	}
	for _, fl := range []inspectFlags{
		{session: "other:work"}, {window: "other:work:form"}, {session: "local:side", window: "local:work:form"},
	} {
		if _, _, err := inspectTarget(fl); err == nil {
			t.Errorf("The command accepted %+v.", fl)
		}
	}
}
