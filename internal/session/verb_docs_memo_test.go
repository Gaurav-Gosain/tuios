package session

import (
	"reflect"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// TestVerbDocsAreTheSameWhenKept asks for every verb's text twice and requires
// the text that the archive holds, also after a caller described the verb.
func TestVerbDocsAreTheSameWhenKept(t *testing.T) {
	all := verbDocTexts()
	for name, entry := range verbRegistry() {
		want := all[name]
		first := describeVerbWith(name, entry, verbDocTextFor(name))
		if got := verbDocTextFor(name); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: kept text %+v, want %+v", name, got, want)
		}
		again := describeVerbWith(name, entry, verbDocTextFor(name))
		a, err := jsonx.Marshal(first)
		if err != nil {
			t.Fatal(err)
		}
		b, err := jsonx.Marshal(again)
		if err != nil {
			t.Fatal(err)
		}
		if string(a) != string(b) {
			t.Fatalf("%s: described as %s, then %s", name, a, b)
		}
	}
}

func BenchmarkVerbDocTextFor(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		verbDocTextFor("set-agent-state")
	}
}
