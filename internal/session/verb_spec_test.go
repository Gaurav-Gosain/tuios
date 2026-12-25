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

func TestVerbSchemasMatchRegistry(t *testing.T) {
	schemas := loadVerbSchemas()
	reg := verbRegistry()
	for name := range reg {
		if _, ok := schemas[name]; !ok {
			t.Errorf("verb %q is in verbRegistry() but missing from verb_schemas.bin.gz", name)
		}
	}
	for name := range schemas {
		if _, ok := reg[name]; !ok {
			t.Errorf("verb %q is in verb_schemas.bin.gz but not registered in verbRegistry()", name)
		}
	}
}
