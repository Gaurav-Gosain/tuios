package conform

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
)

var update = flag.Bool("update", false, "rewrite testdata/vectors")

const vectorDir = "../testdata/vectors"

type vectorFile struct {
	path string
	data []byte
}

func build(t *testing.T) []vectorFile {
	var files []vectorFile
	var index []string
	add := func(v Vector, input []byte) {
		dir := v.Kind
		if v.Message != "" {
			dir += "/" + v.Message
		}
		v.Input = v.Name + ".bin"
		v.InputHex = hex.EncodeToString(input)
		js, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, vectorFile{dir + "/" + v.Name + ".bin", input}, vectorFile{dir + "/" + v.Name + ".json", append(js, '\n')})
		index = append(index, dir+"/"+v.Name+".json")
	}
	value := func(m proto.Message) json.RawMessage {
		raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(v)
		return out
	}
	decoded := func(name string, in []byte) (proto.Message, []byte) {
		m, err := NewMessage(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := proto.Unmarshal(in, m); err != nil {
			t.Fatalf("%s % x: %v", name, in, err)
		}
		clearUnknown(m.ProtoReflect())
		out, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return m, out
	}

	for _, name := range msg.Names {
		h := fnv.New64a()
		_, _ = h.Write([]byte(name))
		r := rand.New(rand.NewPCG(2026, h.Sum64()))
		empty, _ := NewMessage(name)
		add(Vector{Kind: KindMessage, Name: "empty", Message: name, CanonicalHex: "", Value: value(empty), Note: "every field at its zero value encodes to no bytes"}, nil)
		for i := range 3 {
			m, _ := NewMessage(name)
			fill(r, m.ProtoReflect(), 0)
			b, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			add(Vector{Kind: KindMessage, Name: fmt.Sprintf("random-%d", i+1), Message: name, CanonicalHex: hex.EncodeToString(b), Value: value(m), Note: "random field values, fields in number order"}, b)
		}
	}

	stateSync := []struct{ name, message, note, json string }{
		{"whole-screen", "PaneState", "a whole screen: base_seq 0, two rows, two styles, the cursor and the title", `{"pane":"1f:%7","new_seq":"4096","cursor":{"x":2,"y":1,"shape":3,"blink":true},"styles":[{},{"fg":16711680,"attrs":1}],"rows":[{"runs":[{"text":"$ ls"}]},{"y":1,"runs":[{"col":0,"style":1,"text":"ok"}]}],"cols":80,"rows_total":24,"title":"sh"}`},
		{"scroll-diff", "PaneState", "a diff that scrolls two rows and writes the bottom row", `{"pane":"1f:%7","base_seq":"4096","new_seq":"4200","cursor":{"x":2,"y":23},"styles":[{}],"rows":[{"y":23,"runs":[{"text":"$ "}]}],"cols":80,"rows_total":24,"scrolled":2}`},
		{"ack-state", "PaneStateAck", "the client holds the state at seq", `{"pane":"1f:%7","seq":"4200"}`},
		{"ack-output", "PaneStateAck", "the client holds the pane output up to output", `{"pane":"1f:%7","output":"70000"}`},
		{"link-open", "StreamOpen", "a host link stream that names the hub in link", `{"family":"FAMILY_LINK","link":"eyJmcm9tIjoiaHViIn0="}`},
		{"replay", "PaneOutputHeader", "a header with a replay of the screen at seq", `{"pane":"%7","seq":"4200","replay":"G2MbWzFt"}`},
		{"reach-hello", "Hello", "a Hello with caps bit 1 and a client relay key (the RFC 8032 test 2 public key)", `{"version":"1","caps":"3","build":"tuios v0.14.0","relay_key":"PUAXw+hDiVqStwqnTRt+vJyYLM8uxJaMwM1V8Sr0Zgw="}`},
		{"reach-welcome", "Welcome", "a Welcome with a node id (the RFC 8032 test 1 public key), one relay and a ticket, which this codec does not read", `{"session_id":"ABEiM0RVZneImaq7zN3u/w==","caps":"3","principal":"SHA256:abc","node":"11qYAYKxCrfVS/7TyWQHOg7hcvPapiMlrwIaaPcHURo=","relays":["https://relay.example.net/tuios/relay"],"relay_ticket":"AddamAGCsQq31Uv+08lkBzoO4XLz2qYjJa8CGmj3B1EaPUAXw+hDiVqStwqnTRt+vJyYLM8uxJaMwM1V8Sr0ZgwAAAAAZ6GywKurq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6s="}`},
		{"two-candidates", "Paths", "an IPv4-mapped local candidate and an IPv6 reflexive candidate", `{"generation":"1","candidates":[{"ip":"AAAAAAAAAAAAAP//wAACCg==","port":41641,"kind":"CANDIDATE_KIND_LOCAL"},{"ip":"IAENuAAAAAAAAAAAAAAAAQ==","port":41641,"kind":"CANDIDATE_KIND_REFLEXIVE"}]}`},
	}
	for _, s := range stateSync {
		m, _ := NewMessage(s.message)
		if err := protojson.Unmarshal([]byte(s.json), m); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		b, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		add(Vector{Kind: KindMessage, Name: s.name, Message: s.message, CanonicalHex: hex.EncodeToString(b), Value: value(m), Note: s.note}, b)
	}

	decodes := []struct {
		name, message, note string
		in                  []byte
	}{
		{"fields-out-of-order", "Verb", "fields in reverse number order decode as in order", []byte{0x1a, 0x02, '{', '}', 0x12, 0x04, 'p', 'i', 'n', 'g', 0x08, 0x07}},
		{"last-scalar-wins", "Ping", "a scalar field given twice keeps the last value", []byte{0x08, 0x01, 0x08, 0x02}},
		{"last-string-wins", "Verb", "a string field given twice keeps the last value", []byte{0x12, 0x01, 'a', 0x12, 0x01, 'b'}},
		{"message-merge", "PaneState", "a message field given twice merges the two", []byte{0x22, 0x02, 0x08, 0x01, 0x22, 0x02, 0x10, 0x02}},
		{"unknown-fields", "Hello", "unknown fields of every wire type are skipped", []byte{0x08, 0x01, 0x98, 0x06, 0x05, 0xa2, 0x06, 0x01, 'x', 0xad, 0x06, 1, 2, 3, 4, 0xb1, 0x06, 1, 2, 3, 4, 5, 6, 7, 8, 0xbb, 0x06, 0x08, 0x01, 0xbc, 0x06, 0x10, 0x01}},
		{"wrong-wire-type", "Ping", "a known field with the wrong wire type is skipped as unknown", []byte{0x0a, 0x01, 0x00, 0x10, 0x05}},
		{"long-varint", "Ping", "a varint longer than needed decodes to its value", []byte{0x08, 0x81, 0x80, 0x80, 0x00}},
		{"bool-two", "PaneOutputHeader", "a bool with a value other than 0 or 1 is true", []byte{0x18, 0x02}},
		{"unknown-enum", "StreamOpen", "an enum value the schema does not name is kept", []byte{0x08, 0x63}},
		{"negative-int64", "AgentState", "a negative int64 takes ten bytes", []byte{0x30, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}},
		{"empty-message-field", "PaneState", "a message field that is set but empty is kept", []byte{0x22, 0x00}},
		{"repeated-message", "Row", "repeated message fields keep their order", []byte{0x12, 0x02, 0x08, 0x01, 0x08, 0x05, 0x12, 0x02, 0x08, 0x02}},
	}
	for _, d := range decodes {
		m, canonical := decoded(d.message, d.in)
		add(Vector{Kind: KindDecode, Name: d.name, Message: d.message, CanonicalHex: hex.EncodeToString(canonical), Value: value(m), Note: d.note}, d.in)
	}

	rejects := []struct {
		name, message, reason string
		in                    []byte
	}{
		{"truncated-tag", "Ping", "truncated", []byte{0x80}},
		{"truncated-varint", "Ping", "truncated", []byte{0x08, 0x80}},
		{"truncated-fixed32", "Hello", "truncated", []byte{0xad, 0x06, 1, 2}},
		{"length-past-end", "Verb", "truncated", []byte{0x12, 0x05, 'a'}},
		{"invalid-utf8", "Verb", "utf8", []byte{0x12, 0x02, 0xff, 0xfe}},
		{"field-zero", "Ping", "field_number", []byte{0x00, 0x01}},
		{"field-too-large", "Ping", "field_number", []byte{0x80, 0x80, 0x80, 0x80, 0x10, 0x01}},
		{"wire-type-6", "Ping", "wire_type", []byte{0x0e}},
		{"wire-type-7", "Ping", "wire_type", []byte{0x0f}},
		{"stray-end-group", "Ping", "group", []byte{0x0c}},
		{"mismatched-group", "Ping", "group", []byte{0xbb, 0x06, 0xc4, 0x06}},
		{"varint-overflow", "Ping", "overflow", []byte{0x08, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x02}},
		{"bad-nested", "PaneState", "truncated", []byte{0x22, 0x02, 0x08, 0x80}},
	}
	for _, x := range rejects {
		m, _ := NewMessage(x.message)
		if err := proto.Unmarshal(x.in, m); err == nil {
			t.Fatalf("reject vector %s: the official runtime accepts it", x.name)
		}
		add(Vector{Kind: KindReject, Name: x.name, Message: x.message, Error: x.reason}, x.in)
	}

	ping, _ := frame.Append(nil, frame.TypePing, nil)
	out, _ := frame.Append(nil, frame.TypePaneOutput, []byte("hi\r\n"))
	big, _ := frame.Append(nil, frame.Type(300), []byte{7})
	frames := []struct {
		name, err, note string
		in              []byte
		want            []Frame
	}{
		{"empty-ping", "", "a frame with an empty body", ping, []Frame{{3, ""}}},
		{"two-frames", "", "two frames back to back", append(append([]byte{}, ping...), out...), []Frame{{3, ""}, {0x21, "68690d0a"}}},
		{"two-byte-type", "", "a type number above 127", big, []Frame{{300, "07"}}},
		{"long-body", "", "a body of 300 bytes", mustAppend(frame.TypePaneOutput, bytes.Repeat([]byte{'x'}, 300)), []Frame{{0x21, strings.Repeat("78", 300)}}},
		{"truncated-body", "truncated", "the stream ends inside a body", []byte{0x21, 0x05, 'a'}, nil},
		{"truncated-header", "truncated", "the stream ends inside a header", []byte{0x21}, nil},
		{"long-type-varint", "varint", "a type varint longer than needed", []byte{0x83, 0x00, 0x00}, nil},
		{"long-length-varint", "varint", "a length varint longer than needed", []byte{0x03, 0x80, 0x00}, nil},
		{"too-large", "too_large", "a body over 1 MiB", []byte{0x21, 0x81, 0x80, 0x40}, nil},
	}
	for _, f := range frames {
		add(Vector{Kind: KindFrames, Name: f.name, Frames: f.want, Error: f.err, Note: f.note}, f.in)
	}

	idx, _ := json.MarshalIndent(Index{Version: 1, Files: index}, "", "  ")
	files = append(files, vectorFile{"index.json", append(idx, '\n')})
	return files
}

func mustAppend(t frame.Type, body []byte) []byte {
	b, err := frame.Append(nil, t, body)
	if err != nil {
		panic(err)
	}
	return b
}

func clearUnknown(m protoreflect.Message) {
	m.SetUnknown(nil)
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() == protoreflect.MessageKind {
			if fd.IsList() {
				for i := range v.List().Len() {
					clearUnknown(v.List().Get(i).Message())
				}
			} else {
				clearUnknown(v.Message())
			}
		}
		return true
	})
}

func fill(r *rand.Rand, m protoreflect.Message, depth int) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if r.IntN(2) == 0 {
			continue
		}
		if fd.IsList() {
			l := m.Mutable(fd).List()
			for range 1 + r.IntN(2) {
				if fd.Kind() == protoreflect.MessageKind {
					e := l.NewElement()
					fill(r, e.Message(), depth+1)
					l.Append(e)
				} else {
					l.Append(scalar(r, fd))
				}
			}
			continue
		}
		if fd.Kind() == protoreflect.MessageKind {
			if depth < 3 {
				fill(r, m.Mutable(fd).Message(), depth+1)
			}
			continue
		}
		m.Set(fd, scalar(r, fd))
	}
}

func scalar(r *rand.Rand, fd protoreflect.FieldDescriptor) protoreflect.Value {
	u := []uint64{1, 127, 128, 300, 1 << 31, 1<<32 - 1, 1 << 40, math.MaxUint64}[r.IntN(8)]
	switch fd.Kind() {
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(true)
	case protoreflect.EnumKind:
		return protoreflect.ValueOfEnum(protoreflect.EnumNumber(r.IntN(8)))
	case protoreflect.Int32Kind:
		return protoreflect.ValueOfInt32(int32(u))
	case protoreflect.Int64Kind:
		return protoreflect.ValueOfInt64(int64(u))
	case protoreflect.Uint32Kind:
		return protoreflect.ValueOfUint32(uint32(u))
	case protoreflect.Uint64Kind:
		return protoreflect.ValueOfUint64(u)
	case protoreflect.StringKind:
		return protoreflect.ValueOfString([]string{"6dcdafd7", "work", "héllo, 世界", "a", "line\nbreak", "\x00"}[r.IntN(6)])
	case protoreflect.BytesKind:
		return protoreflect.ValueOfBytes([]byte{0x1b, '[', 'm', 0x00, 0xff}[:1+r.IntN(5)])
	}
	panic("unhandled kind " + fd.Kind().String())
}

// TestVectorsAreCurrent fails when the committed vectors differ from what
// build makes. Run go test ./conform -run TestVectorsAreCurrent -update to
// rewrite them after a schema change.
func TestVectorsAreCurrent(t *testing.T) {
	files := build(t)
	if *update {
		if err := os.RemoveAll(vectorDir); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			p := filepath.Join(vectorDir, filepath.FromSlash(f.path))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, f.data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	n := 0
	err := filepath.WalkDir(vectorDir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != len(files) {
		t.Fatalf("testdata/vectors holds %d files, build makes %d: run with -update", n, len(files))
	}
	for _, f := range files {
		got, err := os.ReadFile(filepath.Join(vectorDir, filepath.FromSlash(f.path)))
		if err != nil || !bytes.Equal(got, f.data) {
			t.Fatalf("%s is stale: run with -update", f.path)
		}
	}
}

func runAdapter(t *testing.T, serve func(io.Reader, io.Writer) error) *Report {
	vectors, err := Load(vectorDir)
	if err != nil {
		t.Fatal(err)
	}
	reqR, reqW := io.Pipe()
	respR, respW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := serve(reqR, respW)
		respW.Close()
		done <- err
	}()
	rep, err := Run(NewConn(reqW, respR), vectors)
	reqW.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	return rep
}

// TestGoCodecConforms runs the whole suite against the Go adapter.
func TestGoCodecConforms(t *testing.T) {
	rep := runAdapter(t, ServeGo)
	for _, f := range rep.Failed() {
		t.Errorf("%s %s: %s", f.Vector, f.Op, f.Failure)
	}
	if rep.Skipped != 0 || len(rep.Results) < 200 {
		t.Fatalf("%d checks ran, %d skipped", len(rep.Results), rep.Skipped)
	}
}

// TestRunnerCatchesBrokenAdapters is the negative control: adapters with one
// planted fault each must fail the suite.
func TestRunnerCatchesBrokenAdapters(t *testing.T) {
	faults := map[string]func(Request, Response) Response{
		"accepts malformed bytes": func(q Request, r Response) Response {
			if r.Error != "" && q.Op == OpRoundTrip {
				return Response{Hex: q.Hex}
			}
			return r
		},
		"skips the last field": func(q Request, r Response) Response {
			if q.Op == OpRoundTrip && len(r.Hex) > 4 {
				r.Hex = r.Hex[:len(r.Hex)-2]
			}
			return r
		},
		"drops a decoded field": func(q Request, r Response) Response {
			if q.Op == OpDecode && len(r.Value) > 2 {
				var v map[string]any
				_ = json.Unmarshal(r.Value, &v)
				for k := range v {
					delete(v, k)
					break
				}
				r.Value, _ = json.Marshal(v)
			}
			return r
		},
		"accepts long varints in frames": func(q Request, r Response) Response {
			if q.Op == OpFrames && r.Error != "" {
				return Response{Frames: []Frame{}}
			}
			return r
		},
	}
	for name, fault := range faults {
		t.Run(name, func(t *testing.T) {
			rep := runAdapter(t, func(in io.Reader, out io.Writer) error {
				return serveWith(in, out, fault)
			})
			if len(rep.Failed()) == 0 {
				t.Fatal("the suite passed an adapter with a planted fault")
			}
		})
	}
}

func serveWith(in io.Reader, out io.Writer, fault func(Request, Response) Response) error {
	dec := json.NewDecoder(in)
	for {
		var req Request
		if err := dec.Decode(&req); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		resp := fault(req, answer(req))
		resp.ID = req.ID
		b, _ := json.Marshal(resp)
		if _, err := out.Write(append(b, '\n')); err != nil {
			return err
		}
	}
}
