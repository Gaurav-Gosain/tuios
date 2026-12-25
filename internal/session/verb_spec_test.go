package session

import (
	"slices"
	"strings"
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

// TestVerbRulesHoldTogether checks what the rule columns of the verb table owe
// each other. A row that misses one of these gives a caller more than the
// person allowed, or answers before a task is saved.
func TestVerbRulesHoldTogether(t *testing.T) {
	for name, e := range verbRegistry() {
		if strings.HasSuffix(name, "-task") && e.rules&ruleSaves == 0 {
			t.Errorf("%s changes or reads a task and has no ruleSaves", name)
		}
		if e.rules&ruleTypesNow != 0 && e.rules&ruleTypes == 0 {
			t.Errorf("%s types into a pane at once and has no ruleTypes", name)
		}
		if e.rules&ruleJudgeReads != 0 && e.scope != scopeRead {
			t.Errorf("%s has ruleJudgeReads, which only a read verb takes", name)
		}
		if (e.rules&ruleTransfer != 0) != strings.HasPrefix(name, "transfer-") {
			t.Errorf("%s: ruleTransfer belongs to the transfer verbs and to no other", name)
		}
		if e.grant != scopeUnset && e.grant == e.scope {
			t.Errorf("%s gives grant the same value as scope", name)
		}
		if e.hosted != "" && !slices.ContainsFunc(e.params, func(p verbParam) bool { return p.Name == e.hosted }) {
			t.Errorf("%s names its pane in %q, which is not a parameter", name, e.hosted)
		}
	}
}
