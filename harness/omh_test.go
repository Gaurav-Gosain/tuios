package harness

import (
	"slices"
	"testing"
)

func TestOMHResumeKeepsProfile(t *testing.T) {
	m := testRegistry(t).Lookup("omh")
	if m == nil {
		t.Fatal("OMH manifest is missing")
	}
	for _, tc := range []struct {
		argv []string
		want []string
	}{
		{[]string{"omh", "-p", "review-bot", "--resume", "old"}, []string{"-p", "review-bot"}},
		{[]string{"omh", "--profile", "review-bot"}, []string{"--profile", "review-bot"}},
		{[]string{"omh", "--profile=review-bot"}, []string{"--profile", "review-bot"}},
		{[]string{"omh", "--profile", "unsafe;profile"}, nil},
	} {
		if got := m.Resume.Keep(tc.argv); !slices.Equal(got, tc.want) {
			t.Errorf("Keep(%q) = %q, want %q", tc.argv, got, tc.want)
		}
	}
}

func TestOMHIdentityAndResume(t *testing.T) {
	r := testRegistry(t)
	m := r.Lookup("omh")
	if m == nil {
		t.Fatal("OMH manifest is missing")
	}
	cases := []struct {
		comm string
		argv []string
		exe  string
		want string
	}{
		{"omh", []string{"omh"}, "/opt/venv/bin/python3.14", "omh"},
		{"python3", []string{"python3", "/home/user/.local/bin/omh"}, "/usr/bin/python3.13", "omh"},
		{"node", []string{"node", "/home/user/.local/bin/omh"}, "/usr/bin/node", "omh"},
		{"omh", []string{"omh"}, "/usr/local/bin/unrelated", ""},
		{"grep", []string{"grep", "omh", "README.md"}, "/usr/bin/grep", ""},
		{"python3", []string{"python3", "notes.py", "omh"}, "/usr/bin/python3", ""},
		{"hermes", []string{"hermes"}, "/usr/bin/python3", "hermes"},
	}
	for _, tc := range cases {
		got, _ := r.Identify(tc.comm, tc.argv, tc.exe)
		if got != tc.want {
			t.Errorf("Identify(%q, %q, %q) = %q, want %q", tc.comm, tc.argv, tc.exe, got, tc.want)
		}
	}
	if got := m.Resume.Argv; len(got) != 3 || got[0] != "omh" || got[1] != "--resume" || got[2] != "{session_id}" {
		t.Errorf("OMH resume argv = %q", got)
	}
}
