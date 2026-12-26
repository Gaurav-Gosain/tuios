package config

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestVisibleActionIndex(t *testing.T) {
	var want []ActionSpec
	for _, spec := range Actions() {
		for _, alias := range spec.Aliases {
			if got, ok := LookupAction(alias); !ok || !reflect.DeepEqual(got, spec) {
				t.Fatalf("alias %q does not match %q", alias, spec.Name)
			}
		}
		if spec.Hidden {
			continue
		}
		if spec.Count == 0 {
			want = append(want, spec)
			continue
		}
		for i := 1; i <= int(spec.Count); i++ {
			member := spec
			member.Count = 0
			member.Name += strconv.Itoa(i)
			member.Desc = strings.Replace(spec.Desc, "%d", strconv.Itoa(i), 1)
			want = append(want, member)
		}
	}
	got := VisibleActions()
	if !reflect.DeepEqual(got, want) {
		t.Fatal("visible actions differ from the expanded table")
	}
	got[0].Name = ""
	if _, ok := LookupAction(want[0].Name); !ok || !reflect.DeepEqual(VisibleActions(), want) {
		t.Fatal("an edit changed the action index")
	}
}
