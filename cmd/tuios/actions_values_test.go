package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestCheckActionValues(t *testing.T) {
	a := config.UserAction{Name: "sample", Run: []string{"echo", "ok"}}
	if err := checkActionValues(a, a.Name, map[string]string{"extra": "x"}); err == nil {
		t.Fatal("an action with no arguments accepted an extra value")
	}
	a.Args = []config.ActionArg{{Name: "show", Type: config.ArgBool}}
	if err := checkActionValues(a, a.Name, map[string]string{"show": "maybe"}); err == nil {
		t.Fatal("invalid bool passed the preview check")
	}
	given := map[string]string{"show": "1"}
	if err := checkActionValues(a, a.Name, given); err != nil || given["show"] != "true" {
		t.Fatalf("preview value = %v, %v", given, err)
	}
}
