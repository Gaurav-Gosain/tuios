package conform

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
)

// ServeGo is the adapter of the Go codec in this module. It reads requests
// from r and writes answers to w until r ends. The roundtrip and frames ops
// use the generated codec and the frame package alone. The decode and encode
// ops use the official runtime for the JSON mapping only, and pass every
// message through the generated codec.
func ServeGo(r io.Reader, w io.Writer) error {
	in := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		if errors.Is(err, io.EOF) && len(line) == 0 {
			return nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		var req Request
		resp := Response{}
		if err := json.Unmarshal(line, &req); err != nil {
			resp.Error = "request is not JSON"
		} else {
			resp = answer(req)
		}
		resp.ID = req.ID
		out, err := json.Marshal(resp)
		if err != nil {
			return err
		}
		if _, err := w.Write(append(out, '\n')); err != nil {
			return err
		}
	}
}

func answer(req Request) Response {
	var resp Response
	fail := func(err error) Response { return Response{Error: err.Error()} }
	switch req.Op {
	case OpHello:
		resp.Name = "tuios.dev/trp (Go)"
		resp.Ops = []string{OpRoundTrip, OpDecode, OpEncode, OpFrames}
	case OpRoundTrip, OpDecode:
		b, err := hex.DecodeString(req.Hex)
		if err != nil {
			return fail(err)
		}
		m := msg.New(req.Message)
		if m == nil {
			return fail(errors.New("unknown message"))
		}
		if err := m.Unmarshal(b); err != nil {
			return fail(err)
		}
		canonical := m.AppendProto(nil)
		if req.Op == OpRoundTrip {
			resp.Hex = hex.EncodeToString(canonical)
			break
		}
		om, err := NewMessage(req.Message)
		if err != nil {
			return fail(err)
		}
		if err := proto.Unmarshal(canonical, om); err != nil {
			return fail(err)
		}
		v, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(om)
		if err != nil {
			return fail(err)
		}
		resp.Value = v
	case OpEncode:
		om, err := NewMessage(req.Message)
		if err != nil {
			return fail(err)
		}
		if err := protojson.Unmarshal(req.Value, om); err != nil {
			return fail(err)
		}
		b, err := proto.Marshal(om)
		if err != nil {
			return fail(err)
		}
		m := msg.New(req.Message)
		if err := m.Unmarshal(b); err != nil {
			return fail(err)
		}
		resp.Hex = hex.EncodeToString(m.AppendProto(nil))
	case OpFrames:
		b, err := hex.DecodeString(req.Hex)
		if err != nil {
			return fail(err)
		}
		resp.Frames = []Frame{}
		for len(b) > 0 {
			f, rest, err := frame.Parse(b)
			if err != nil {
				return fail(err)
			}
			resp.Frames = append(resp.Frames, Frame{Type: uint64(f.Type), BodyHex: hex.EncodeToString(f.Body)})
			b = rest
		}
	default:
		return fail(errors.New("unknown op"))
	}
	return resp
}
