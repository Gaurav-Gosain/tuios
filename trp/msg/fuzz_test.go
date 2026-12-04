package msg

import (
	"bytes"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func clearUnknown(m protoreflect.Message) {
	m.SetUnknown(nil)
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() != protoreflect.MessageKind {
			return true
		}
		if fd.IsList() {
			l := v.List()
			for i := range l.Len() {
				clearUnknown(l.Get(i).Message())
			}
			return true
		}
		clearUnknown(v.Message())
		return true
	})
}

// FuzzDecode is a differential fuzz test against the official runtime: for
// any input, the generated decoder accepts it exactly when the official one
// does, and then both hold the same message.
func FuzzDecode(f *testing.F) {
	f.Add(uint8(0), []byte{})
	f.Add(uint8(4), []byte{0x08, 0x01, 0x10, 0x01, 0x1a, 0x03, 'a', 'b', 'c'})
	f.Add(uint8(17), []byte{0x22, 0x02, 0x08, 0x05, 0x32, 0x06, 0x12, 0x04, 0x1a, 0x02, 'h', 'i'})
	f.Add(uint8(3), []byte{0x0b, 0x10, 0x01, 0x0c})
	f.Add(uint8(9), []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01})
	f.Fuzz(func(t *testing.T, idx uint8, data []byte) {
		name := Names[int(idx)%len(Names)]
		om := official(t, name)
		oerr := proto.Unmarshal(data, om)
		ours := New(name)
		cerr := ours.Unmarshal(data)
		alias := New(name)
		aerr := alias.UnmarshalAlias(data)
		if (oerr == nil) != (cerr == nil) || (cerr == nil) != (aerr == nil) {
			t.Fatalf("%s: official error %v, Unmarshal error %v, UnmarshalAlias error %v\n% x", name, oerr, cerr, aerr, data)
		}
		if oerr != nil {
			return
		}
		clearUnknown(om.ProtoReflect())
		want, err := deterministic.Marshal(om)
		if err != nil {
			t.Fatal(err)
		}
		if got := ours.AppendProto(nil); !bytes.Equal(got, want) {
			t.Fatalf("%s: Unmarshal differs\nofficial % x\nours     % x\ninput    % x", name, want, got, data)
		}
		if got := alias.AppendProto(nil); !bytes.Equal(got, want) {
			t.Fatalf("%s: UnmarshalAlias differs", name)
		}
	})
}
