package voice

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
)

func TestEvents(t *testing.T) {
	var v Text
	for _, step := range []struct {
		events string
		want   Text
	}{
		{`[{"type":"partial","open":[{"text":"run"}],"tail":[{"text":"test"}]}]`, Text{Open: "run test"}},
		{`[{"type":"commit","words":[{"text":"Run"},{"text":"tests."}]},{"type":"partial","open":[{"text":"Edit"}],"tail":[{"text":"main"},{"text":".go","join":true}]}]`, Text{Settled: "Run tests.", Open: " Edit main.go"}},
		{`[{"type":"commit","words":[{"text":"Edit"},{"text":"main.go."}]}]`, Text{Settled: "Run tests. Edit main.go."}},
		{`[{"type":"replace","words":[{"text":"Done."}]}]`, Text{Settled: "Done."}},
	} {
		got, err := v.apply(step.events)
		if err != nil || got != step.want {
			t.Fatalf("%+v %v", got, err)
		}
	}
}

func TestInstallChecksBothDigests(t *testing.T) {
	store := Store(t.TempDir())
	var zipped bytes.Buffer
	w := gzip.NewWriter(&zipped)
	raw := []byte("checked file")
	w.Write(raw)
	w.Close()
	a := asset{"test", int64(len(raw)), int64(zipped.Len()), fmt.Sprintf("%x", sha256.Sum256(raw)), fmt.Sprintf("%x", sha256.Sum256(zipped.Bytes()))}
	if err := store.unpack(a, bytes.NewReader(zipped.Bytes())); err != nil || !store.valid(a) {
		t.Fatal(err)
	}
	bad := a
	bad.digest = ""
	if store.unpack(bad, bytes.NewReader(zipped.Bytes())) == nil {
		t.Fatal("Accepted a bad file")
	}
	bad = a
	bad.compressed = ""
	if store.unpack(bad, bytes.NewReader(zipped.Bytes())) == nil {
		t.Fatal("Accepted a bad archive")
	}
	if !store.valid(a) {
		t.Fatal("Lost the installed file")
	}
	os.WriteFile(store.path(a), []byte("changed"), 0600)
	if store.valid(a) {
		t.Fatal("Read a damaged file")
	}
}
