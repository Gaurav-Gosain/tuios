package voice

import (
	"strings"
	"testing"
)

func TestCorrect(t *testing.T) {
	v := NewVocabulary("main.go", "userID", "StartServer", "parseConfig", "fix-login")
	for in, want := range map[string]string{
		"OpenMain.go and check the go routine.":               "Open main.go and check the goroutine.",
		"Run GitRebase.":                                      "Run git rebase.",
		"Show the diff in main.co!":                           "Show the diff in main.go!",
		"Open main dot go.":                                   "Open main.go.",
		"Start a new session in 2EOS.":                        "Start a new session in tuios.",
		"Type camel case user I D.":                           "Type userID.",
		"Find the caller of start server.":                    "Find the caller of StartServer.",
		"Rename the field to parse konfig":                    "Rename the field to parseConfig",
		"Switch to the fix login branch.":                     "Switch to the fix-login branch.",
		"Use dash dash force under slash internal slash app.": "Use --force under /internal/app.",
		"One new line two":                                    "One new line two",
		"We need to start server repairs.":                    "We need to start server repairs.",
		"Let's get status updates.":                           "Let's get status updates.",
		"Go, routine as usual.":                               "Go, routine as usual.",
		"Привет!  Hi.":                                        "Привет!  Hi.",
	} {
		var before, after strings.Builder
		for _, p := range v.Correct(in, false) {
			before.WriteString(p.Heard)
			if p.Suggestion != "" {
				after.WriteString(p.Suggestion)
			} else {
				after.WriteString(p.Heard)
			}
		}
		if before.String() != in || after.String() != want {
			t.Errorf("%q -> %q, want %q (restore %q)", in, after.String(), want, before.String())
		}
	}
	if p := v.Correct("One new line two", true); len(p) != 3 || p[1].Suggestion != "\n" || p[1].Heard != " new line " {
		t.Errorf("%+v", p)
	}
}

func TestAmbiguousNames(t *testing.T) {
	v := NewVocabulary("userID", "user_id", "foo\nbar", "../main.go")
	for _, s := range []string{"Type user id", "Open main dot go", "Type foo bar"} {
		if p := v.Correct(s, false); len(p) != 1 || p[0].Suggestion != "" {
			t.Errorf("%+v", p)
		}
	}
}

func TestKeepPlainWords(t *testing.T) {
	v := NewVocabulary("fix-me", "main.go", "LoadFile", "file-name")
	for _, s := range []string{
		"The shop will slash prices again.",
		"Please fix me a drink.",
		"They found a new line of work.",
		"Let us go on the main road.",
		"Open the main gate.",
		"I ran two miles after work.",
		"Please check /main.go first.",
		"I have to get status updates.",
		"That is a good routine.",
	} {
		if p := v.Correct(s, false); len(p) != 1 || p[0].Heard != s || p[0].Suggestion != "" {
			t.Errorf("%q became %+v", s, p)
		}
	}
}
