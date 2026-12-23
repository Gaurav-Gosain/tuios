package session

import (
	"slices"
	"testing"
)

func TestParseVerbParams(t *testing.T) {
	if got := parseVerbParams(""); got != nil {
		t.Fatalf("parseVerbParams(\"\") = %#v, want nil", got)
	}
	if got := parseVerbParams("-"); got == nil || len(got) != 0 {
		t.Fatalf("parseVerbParams(\"-\") = %#v, want empty non-nil slice", got)
	}
	got := parseVerbParams("*id;session;?age:int;flag:bool=false;kind{a|b|};scope@scope_names")
	want := []verbParam{
		{Name: "id", Type: "string", Required: true},
		{Name: "session", Type: "string"},
		{Name: "age", Type: "int", Nullable: true},
		{Name: "flag", Type: "bool", Default: "false"},
		{Name: "kind", Type: "string", Accepted: []string{"a", "b", ""}},
		{Name: "scope", Type: "string", Accepted: scopeNames},
	}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Name != want[i].Name || got[i].Type != want[i].Type ||
			got[i].Required != want[i].Required || got[i].Nullable != want[i].Nullable ||
			got[i].Default != want[i].Default || !slices.Equal(got[i].Accepted, want[i].Accepted) {
			t.Errorf("param[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}
