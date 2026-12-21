package main

import (
	"os"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "tuios.dev/trp/internal/pb"
)

// TestReferenceCodeIsCurrent fails when internal/pb/tuios.pb.go, the
// official runtime code the differential tests in msg compare against, lacks
// a message or field of proto/tuios.proto or numbers it differently. A stale
// reference makes the fuzz test report the official decoder dropping a field
// it does not know. Run go generate ./internal/pb in trp/ after a schema
// change.
func TestReferenceCodeIsCurrent(t *testing.T) {
	src, err := os.ReadFile("../../proto/tuios.proto")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parse(string(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range f.messages {
		full := protoreflect.FullName(f.pkg + "." + m.name)
		mt, err := protoregistry.GlobalTypes.FindMessageByName(full)
		if err != nil {
			t.Errorf("%s is missing from internal/pb: run go generate ./internal/pb in trp/", full)
			continue
		}
		fds := mt.Descriptor().Fields()
		if fds.Len() != len(m.fields) {
			t.Errorf("%s: internal/pb has %d fields, the schema has %d: run go generate ./internal/pb in trp/", full, fds.Len(), len(m.fields))
		}
		for _, fl := range m.fields {
			fd := fds.ByNumber(protoreflect.FieldNumber(fl.number))
			if fd == nil || string(fd.Name()) != fl.name || fd.IsList() != fl.repeated {
				t.Errorf("%s: field %d %s differs in internal/pb: run go generate ./internal/pb in trp/", full, fl.number, fl.name)
			}
		}
	}
}
