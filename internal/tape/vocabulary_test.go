package tape

import (
	"strings"
	"testing"
)

func TestTapeVocabulary(t *testing.T) {
	for word, tt := range KeywordTokenMap {
		if LookupKeyword(strings.ToUpper(word)) != tt || string(tt) != word {
			t.Errorf("keyword %q differs from %q", word, tt)
		}
		if tt.IsCommand() != (tt != TokenTrue && tt != TokenFalse) {
			t.Errorf("unexpected command status for %q", word)
		}
	}
	for _, name := range []CommandType{CommandTypeType, CommandTypeSleep, CommandTypeWait, CommandTypeWaitUntilRegex, CommandTypeKeyCombo, CommandTypeComment} {
		if !name.IsCommand() {
			t.Errorf("missing special command %q", name)
		}
	}
	for name := range argSpecs {
		if got, ok := ResolveCommandName(strings.ToUpper(string(name))); !ok || got != name {
			t.Errorf("resolved %q as %q", name, got)
		}
	}
	for text, want := range map[string]CommandType{
		"focus": CommandTypeFocus, "FO-CUS": CommandTypeFocus,
		"notify": CommandTypeShowNotification, "wait_until_regex": CommandTypeWaitUntilRegex,
	} {
		if got, ok := ResolveCommandName(text); !ok || got != want {
			t.Errorf("resolved %q as %q, want %q", text, got, want)
		}
	}
	if TokenIdentifier.IsCommand() || TokenType("enter").IsCommand() || CommandType("enter").IsCommand() {
		t.Fatal("an identifier or a noncanonical name counts as a command")
	}
}
