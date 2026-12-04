// Package conform runs the TRP conformance suite against an SDK.
//
// The suite is the test vectors in testdata/vectors of this module. An SDK
// takes part through an adapter: a program that reads requests from its
// standard input and writes answers to its standard output, one JSON object
// per line. The runner sends each vector as requests and checks the answers.
// docs/protocol/TRP.md describes the adapter protocol. cmd/trpconform is the
// command line runner, and "trpconform -adapter" is the adapter of the Go
// codec in this module.
package conform

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "tuios.dev/trp/internal/pb"
)

// Kinds of vectors.
const (
	// KindMessage is a message in canonical form. The adapter must decode it
	// and encode it back to the same bytes, decode it to its JSON value and
	// encode the JSON value to the same bytes.
	KindMessage = "message"
	// KindDecode is a message in a valid form that is not canonical: fields
	// out of order, repeated, unknown or with long varints. The adapter must
	// decode it and encode the canonical bytes.
	KindDecode = "decode"
	// KindReject is malformed message bytes. The adapter must refuse them.
	KindReject = "reject"
	// KindFrames is a byte stream of frames. The adapter must split it into
	// the frames listed, or refuse it when Error is set.
	KindFrames = "frames"
)

// Ops of the adapter protocol.
const (
	OpHello     = "hello"
	OpRoundTrip = "roundtrip"
	OpDecode    = "decode"
	OpEncode    = "encode"
	OpFrames    = "frames"
)

// Vector is one test vector, as stored in its JSON file.
type Vector struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Message string `json:"message,omitempty"`
	// Input is the file with the input bytes, beside the JSON file.
	Input string `json:"input"`
	// InputHex is the input bytes in hex, the same bytes as the Input file.
	InputHex string `json:"input_hex"`
	// CanonicalHex is the canonical encoding of the decoded message.
	CanonicalHex string `json:"canonical_hex,omitempty"`
	// Value is the message in the proto3 JSON mapping, with the field names
	// of the schema.
	Value json.RawMessage `json:"value,omitempty"`
	// Frames are the frames in a frames vector.
	Frames []Frame `json:"frames,omitempty"`
	// Error names the reason the input is malformed. An adapter may give any
	// error text: only the refusal counts.
	Error string `json:"error,omitempty"`
	// Note says in plain words what the vector checks.
	Note string `json:"note,omitempty"`
}

// Frame is one frame of a frames vector.
type Frame struct {
	Type    uint64 `json:"type"`
	BodyHex string `json:"body_hex"`
}

// Index lists the vector files, relative to the folder of the index.
type Index struct {
	Version int      `json:"version"`
	Files   []string `json:"files"`
}

// Load reads the index in dir and every vector it lists. It checks that each
// input file holds the bytes of its InputHex.
func Load(dir string) ([]Vector, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, fmt.Errorf("index.json: %w", err)
	}
	if idx.Version != 1 {
		return nil, fmt.Errorf("index.json: version %d, this runner reads version 1", idx.Version)
	}
	var out []Vector
	for _, f := range idx.Files {
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		var v Vector
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		in, err := os.ReadFile(filepath.Join(dir, filepath.Dir(filepath.FromSlash(f)), v.Input))
		if err != nil {
			return nil, err
		}
		if hex.EncodeToString(in) != v.InputHex {
			return nil, fmt.Errorf("%s: input file and input_hex differ", f)
		}
		out = append(out, v)
	}
	return out, nil
}

// Request is one line the runner writes to the adapter.
type Request struct {
	ID      int             `json:"id"`
	Op      string          `json:"op"`
	Message string          `json:"message,omitempty"`
	Hex     string          `json:"hex,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
}

// Response is one line the adapter writes back.
type Response struct {
	ID     int             `json:"id"`
	Hex    string          `json:"hex,omitempty"`
	Value  json.RawMessage `json:"value,omitempty"`
	Frames []Frame         `json:"frames,omitempty"`
	Error  string          `json:"error,omitempty"`
	// Name and Ops answer the hello op: the SDK name and the ops it serves.
	Name string   `json:"name,omitempty"`
	Ops  []string `json:"ops,omitempty"`
}

// Result is the outcome of one check.
type Result struct {
	Vector string
	Op     string
	// Failure is empty when the check passed.
	Failure string
}

// Report is the outcome of a run.
type Report struct {
	SDK     string
	Results []Result
	// Skipped counts checks of ops the adapter does not serve.
	Skipped int
}

// Failed returns the checks that failed.
func (r *Report) Failed() []Result {
	var out []Result
	for _, x := range r.Results {
		if x.Failure != "" {
			out = append(out, x)
		}
	}
	return out
}

// Conn is the link to an adapter: requests go to W, answers come from R.
type Conn struct {
	w  io.Writer
	r  *bufio.Reader
	id int
}

// NewConn returns a Conn that writes requests to w and reads answers from r.
func NewConn(w io.Writer, r io.Reader) *Conn {
	return &Conn{w: w, r: bufio.NewReaderSize(r, 1<<20)}
}

// Call sends one request and reads its answer.
func (c *Conn) Call(req Request) (Response, error) {
	c.id++
	req.ID = c.id
	line, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	if _, err := c.w.Write(append(line, '\n')); err != nil {
		return Response{}, fmt.Errorf("write to adapter: %w", err)
	}
	ans, err := c.r.ReadBytes('\n')
	if err != nil {
		return Response{}, fmt.Errorf("read from adapter: %w", err)
	}
	var resp Response
	if err := json.Unmarshal(ans, &resp); err != nil {
		return Response{}, fmt.Errorf("adapter answer is not JSON: %q", bytes.TrimSpace(ans))
	}
	if resp.ID != req.ID {
		return Response{}, fmt.Errorf("adapter answered id %d to request %d", resp.ID, req.ID)
	}
	return resp, nil
}

// Run sends every vector to the adapter on c and checks the answers. It
// returns an error only when the link to the adapter fails.
func Run(c *Conn, vectors []Vector) (*Report, error) {
	hello, err := c.Call(Request{Op: OpHello})
	if err != nil {
		return nil, err
	}
	rep := &Report{SDK: hello.Name}
	serves := func(op string) bool { return slices.Contains(hello.Ops, op) }
	check := func(v Vector, op string, req Request, judge func(Response) string) error {
		if !serves(op) {
			rep.Skipped++
			return nil
		}
		req.Op = op
		resp, err := c.Call(req)
		if err != nil {
			return err
		}
		rep.Results = append(rep.Results, Result{Vector: v.Kind + "/" + v.Name, Op: op, Failure: judge(resp)})
		return nil
	}
	for _, v := range vectors {
		var err error
		switch v.Kind {
		case KindMessage, KindDecode:
			err = check(v, OpRoundTrip, Request{Message: v.Message, Hex: v.InputHex}, func(r Response) string {
				if r.Error != "" {
					return "refused a valid message: " + r.Error
				}
				if r.Hex != v.CanonicalHex {
					return fmt.Sprintf("encoded %s, want %s", r.Hex, v.CanonicalHex)
				}
				return ""
			})
			if err == nil {
				err = check(v, OpDecode, Request{Message: v.Message, Hex: v.InputHex}, func(r Response) string {
					if r.Error != "" {
						return "refused a valid message: " + r.Error
					}
					return sameValue(v.Message, r.Value, v.Value)
				})
			}
			if err == nil && v.Kind == KindMessage {
				err = check(v, OpEncode, Request{Message: v.Message, Value: v.Value}, func(r Response) string {
					if r.Error != "" {
						return "refused a valid value: " + r.Error
					}
					if r.Hex != v.CanonicalHex {
						return fmt.Sprintf("encoded %s, want %s", r.Hex, v.CanonicalHex)
					}
					return ""
				})
			}
		case KindReject:
			err = check(v, OpRoundTrip, Request{Message: v.Message, Hex: v.InputHex}, func(r Response) string {
				if r.Error == "" {
					return "accepted malformed bytes (" + v.Error + ")"
				}
				return ""
			})
		case KindFrames:
			err = check(v, OpFrames, Request{Hex: v.InputHex}, func(r Response) string {
				if v.Error != "" {
					if r.Error == "" {
						return "accepted a malformed stream (" + v.Error + ")"
					}
					return ""
				}
				if r.Error != "" {
					return "refused a valid stream: " + r.Error
				}
				if !slices.Equal(r.Frames, v.Frames) {
					return fmt.Sprintf("frames %v, want %v", r.Frames, v.Frames)
				}
				return ""
			})
		default:
			err = fmt.Errorf("vector %s: unknown kind %q", v.Name, v.Kind)
		}
		if err != nil {
			return rep, err
		}
	}
	return rep, nil
}

// NewMessage returns an empty official message for a schema message name.
func NewMessage(name string) (proto.Message, error) {
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName("tuios.trp.v1." + name))
	if err != nil {
		return nil, fmt.Errorf("unknown message %q", name)
	}
	return mt.New().Interface(), nil
}

func sameValue(name string, got, want json.RawMessage) string {
	g, err := NewMessage(name)
	if err != nil {
		return err.Error()
	}
	w, _ := NewMessage(name)
	if err := protojson.Unmarshal(got, g); err != nil {
		return "decoded value is not valid proto3 JSON: " + err.Error()
	}
	if err := protojson.Unmarshal(want, w); err != nil {
		return "vector value is not valid proto3 JSON: " + err.Error()
	}
	if !proto.Equal(g, w) {
		return fmt.Sprintf("decoded %s, want %s", got, want)
	}
	return ""
}
