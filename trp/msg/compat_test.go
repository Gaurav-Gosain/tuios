package msg

import (
	"bytes"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "tuios.dev/trp/internal/pb"
)

func official(t testing.TB, name string) proto.Message {
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName("tuios.trp.v1." + name))
	if err != nil {
		t.Fatalf("official type %s: %v", name, err)
	}
	return mt.New().Interface()
}

var deterministic = proto.MarshalOptions{Deterministic: true}

func randOfficial(r *rand.Rand, m protoreflect.Message, depth int) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if r.IntN(3) == 0 {
			continue
		}
		if fd.IsList() {
			l := m.Mutable(fd).List()
			for range r.IntN(4) {
				if fd.Kind() == protoreflect.MessageKind {
					e := l.NewElement()
					randOfficial(r, e.Message(), depth+1)
					l.Append(e)
				} else {
					l.Append(randValue(r, fd))
				}
			}
			continue
		}
		if fd.Kind() == protoreflect.MessageKind {
			if depth < 4 {
				randOfficial(r, m.Mutable(fd).Message(), depth+1)
			}
			continue
		}
		m.Set(fd, randValue(r, fd))
	}
}

func randUint(r *rand.Rand) uint64 {
	switch r.IntN(5) {
	case 0:
		return 0
	case 1:
		return math.MaxUint64 - r.Uint64N(3)
	case 2:
		return uint64(r.IntN(300))
	case 3:
		return 1 << r.IntN(64)
	}
	return r.Uint64()
}

func randString(r *rand.Rand) string {
	runes := []rune{'a', 'Z', ' ', 0, 0x7f, 0x80, 0x7ff, 0x800, 0xffff, 0x10000, 0x10ffff, 'é', '界'}
	var b []rune
	for range r.IntN(300) {
		b = append(b, runes[r.IntN(len(runes))])
	}
	return string(b)
}

func randValue(r *rand.Rand, fd protoreflect.FieldDescriptor) protoreflect.Value {
	u := randUint(r)
	switch fd.Kind() {
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(u&1 == 1)
	case protoreflect.EnumKind:
		return protoreflect.ValueOfEnum(protoreflect.EnumNumber(int32(u)))
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return protoreflect.ValueOfInt32(int32(u))
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return protoreflect.ValueOfInt64(int64(u))
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return protoreflect.ValueOfUint32(uint32(u))
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return protoreflect.ValueOfUint64(u)
	case protoreflect.FloatKind:
		return protoreflect.ValueOfFloat32(math.Float32frombits(uint32(u)))
	case protoreflect.DoubleKind:
		return protoreflect.ValueOfFloat64(math.Float64frombits(u))
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(randString(r))
	case protoreflect.BytesKind:
		b := make([]byte, r.IntN(300))
		for i := range b {
			b[i] = byte(r.Uint32())
		}
		return protoreflect.ValueOfBytes(b)
	}
	panic(fmt.Sprint("unhandled kind ", fd.Kind()))
}

func randOurs(r *rand.Rand, v reflect.Value, depth int) {
	t := v.Type()
	for i := range t.NumField() {
		f := v.Field(i)
		if !t.Field(i).IsExported() || r.IntN(3) == 0 {
			continue
		}
		switch f.Kind() {
		case reflect.Pointer:
			if depth < 4 {
				f.Set(reflect.New(f.Type().Elem()))
				randOurs(r, f.Elem(), depth+1)
			}
		case reflect.Slice:
			if f.Type().Elem().Kind() == reflect.Uint8 {
				f.SetBytes(randBytes(r))
				continue
			}
			n := r.IntN(4)
			s := reflect.MakeSlice(f.Type(), n, n)
			for j := range n {
				randScalar(r, s.Index(j), depth)
			}
			f.Set(s)
		default:
			randScalar(r, f, depth)
		}
	}
}

func randBytes(r *rand.Rand) []byte {
	b := make([]byte, r.IntN(300))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func randScalar(r *rand.Rand, f reflect.Value, depth int) {
	u := randUint(r)
	switch f.Kind() {
	case reflect.Struct:
		randOurs(r, f, depth+1)
	case reflect.Bool:
		f.SetBool(u&1 == 1)
	case reflect.Int32, reflect.Int64:
		f.SetInt(int64(u))
	case reflect.Uint32, reflect.Uint64:
		f.SetUint(u)
	case reflect.String:
		f.SetString(randString(r))
	case reflect.Slice:
		f.SetBytes(randBytes(r))
	default:
		panic(fmt.Sprint("unhandled kind ", f.Kind()))
	}
}

// TestOfficialToOurs encodes random messages with the official runtime,
// decodes them with the generated codec in both modes, and checks that the
// generated encoder gives back the same bytes.
func TestOfficialToOurs(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, name := range Names {
		t.Run(name, func(t *testing.T) {
			for i := range 500 {
				om := official(t, name)
				randOfficial(r, om.ProtoReflect(), 0)
				want, err := deterministic.Marshal(om)
				if err != nil {
					t.Fatal(err)
				}
				ours := New(name)
				for _, alias := range []bool{false, true} {
					var err error
					if alias {
						err = ours.UnmarshalAlias(want)
					} else {
						err = ours.Unmarshal(want)
					}
					if err != nil {
						t.Fatalf("case %d alias %v: decode: %v", i, alias, err)
					}
					got := ours.AppendProto(nil)
					if !bytes.Equal(got, want) {
						t.Fatalf("case %d alias %v: bytes differ\nofficial % x\nours     % x", i, alias, want, got)
					}
					if ours.ProtoSize() != len(want) {
						t.Fatalf("case %d: ProtoSize %d, len %d", i, ours.ProtoSize(), len(want))
					}
				}
			}
		})
	}
}

// TestOursToOfficial encodes random generated messages, decodes them with the
// official runtime, and checks that its encoder gives back the same bytes.
func TestOursToOfficial(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, name := range Names {
		t.Run(name, func(t *testing.T) {
			for i := range 500 {
				ours := New(name)
				randOurs(r, reflect.ValueOf(ours).Elem(), 0)
				b := ours.AppendProto(nil)
				if len(b) != ours.ProtoSize() {
					t.Fatalf("case %d: ProtoSize %d, len %d", i, ours.ProtoSize(), len(b))
				}
				om := official(t, name)
				if err := proto.Unmarshal(b, om); err != nil {
					t.Fatalf("case %d: official decode: %v\n% x", i, err, b)
				}
				again, err := deterministic.Marshal(om)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(again, b) {
					t.Fatalf("case %d: bytes differ\nours     % x\nofficial % x", i, b, again)
				}
			}
		})
	}
}

// TestReuse decodes messages of different shapes into one value, in both
// modes, and checks that nothing from an earlier message survives.
func TestReuse(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, name := range Names {
		ours := New(name)
		var inputs, snapshots [][]byte
		for i := range 300 {
			om := official(t, name)
			randOfficial(r, om.ProtoReflect(), 0)
			want, _ := deterministic.Marshal(om)
			buf := bytes.Clone(want)
			var err error
			if i%2 == 0 {
				err = ours.UnmarshalAlias(buf)
			} else {
				err = ours.Unmarshal(buf)
			}
			if err != nil {
				t.Fatal(err)
			}
			inputs, snapshots = append(inputs, buf), append(snapshots, bytes.Clone(buf))
			for j := range inputs {
				if !bytes.Equal(inputs[j], snapshots[j]) {
					t.Fatalf("%s case %d: decoding wrote into the input of case %d", name, i, j)
				}
			}
			if got := ours.AppendProto(nil); !bytes.Equal(got, want) {
				t.Fatalf("%s case %d: reused value differs\nwant % x\ngot  % x", name, i, want, got)
			}
			if i%2 == 1 {
				scratch := bytes.Clone(buf)
				if err := ours.Unmarshal(scratch); err != nil {
					t.Fatal(err)
				}
				for j := range scratch {
					scratch[j] = 0xff
				}
				if got := ours.AppendProto(nil); !bytes.Equal(got, want) {
					t.Fatalf("%s case %d: Unmarshal kept a reference to its input", name, i)
				}
			}
		}
	}
}

// TestRejectsInvalidUTF8 checks the proto3 rule that a string field holds
// valid UTF-8, as the official runtime enforces it.
func TestRejectsInvalidUTF8(t *testing.T) {
	b := []byte{0x12, 0x02, 0xff, 0xfe}
	if utf8.Valid(b[2:]) {
		t.Fatal("test bytes are valid UTF-8")
	}
	var v Verb
	if err := v.Unmarshal(b); err == nil {
		t.Fatal("Verb.Unmarshal accepted invalid UTF-8 in name")
	}
	if err := proto.Unmarshal(b, official(t, "Verb")); err == nil {
		t.Fatal("official runtime accepted invalid UTF-8; the test premise is wrong")
	}
}
