package main

import (
	"strings"
	"testing"
)

func TestReviewNamesTheLinkedSession(t *testing.T) {
	if err := reviewTargetRefusal("demo", ""); err != nil {
		t.Fatal(err)
	}
	err := reviewTargetRefusal("build:demo", "")
	if err == nil || !strings.Contains(err.Error(), "build:demo") {
		t.Fatalf("expected a refusal for build:demo, got %v", err)
	}
}
