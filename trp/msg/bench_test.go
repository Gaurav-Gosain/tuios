package msg

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
)

func handTagV(b []byte, f int, v uint64) []byte {
	if v == 0 {
		return b
	}
	return binary.AppendUvarint(binary.AppendUvarint(b, uint64(f<<3)), v)
}

func handTagB(b []byte, f int, s string) []byte {
	if len(s) == 0 {
		return b
	}
	b = binary.AppendUvarint(binary.AppendUvarint(b, uint64(f<<3|2)), uint64(len(s)))
	return append(b, s...)
}

func handInput(b []byte, m *Input) []byte {
	b = handTagV(b, 1, m.Seq)
	return handTagB(b, 2, string(m.Data))
}

func handAgentState(b []byte, m *AgentState) []byte {
	b = handTagB(b, 1, m.Pane)
	b = handTagB(b, 2, m.State)
	b = handTagB(b, 3, m.Harness)
	b = handTagB(b, 4, m.Title)
	b = handTagV(b, 5, m.Tokens)
	b = handTagV(b, 6, uint64(m.UnixMS))
	return handTagB(b, 7, m.Session)
}

func fixInput() *Input { return &Input{Seq: 123456, Data: []byte("a")} }

func fixAgentState() *AgentState {
	return &AgentState{Pane: "6dcdafd7", State: "working", Harness: "claude-code", Title: "Refactor the link layer to use QUIC streams", Tokens: 48213, UnixMS: 1764820000000, Session: "work"}
}

func fixPaneState() *PaneState {
	m := &PaneState{Pane: "6dcdafd7", BaseSeq: 1000, NewSeq: 1042, Cursor: &Cursor{X: 31, Y: 39}, Cols: 120, RowsTotal: 40}
	m.Styles = []Style{{Fg: 1<<24 | 0xc0caf5}, {Fg: 1<<24 | 0xbb9af7, Attrs: 1}, {Fg: 1<<24 | 0x9ece6a}}
	for y := range 40 {
		m.Rows = append(m.Rows, Row{Y: uint32(y), Runs: []Run{
			{Col: 0, Style: 1, Text: "func "}, {Col: 5, Style: 0, Text: "(m *Mux) handle(ctx context.Context, f frame.Frame) error {"},
			{Col: 62, Style: 2, Text: "// the urgent lane"},
		}})
	}
	return m
}

func nsPerCall(fn func(), calls int) float64 {
	start := time.Now()
	for range calls {
		fn()
	}
	return float64(time.Since(start).Nanoseconds()) / float64(calls)
}

// TestEncodeBudget is the perf budget of the generated encoder: at most 2x
// the time of the hand encoder on the same message. The two take turns, so a
// machine that gets slower for a while slows both.
func TestEncodeBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	in, ag := fixInput(), fixAgentState()
	buf := make([]byte, 0, 256)
	cases := []struct {
		name      string
		gen, hand func()
	}{
		{"Input", func() { buf = in.AppendProto(buf[:0]) }, func() { buf = handInput(buf[:0], in) }},
		{"AgentState", func() { buf = ag.AppendProto(buf[:0]) }, func() { buf = handAgentState(buf[:0], ag) }},
	}
	for _, c := range cases {
		g, h := math.Inf(1), math.Inf(1)
		const calls = 200_000
		for range 40 {
			g = min(g, nsPerCall(c.gen, calls))
			h = min(h, nsPerCall(c.hand, calls))
		}
		t.Logf("%s: generated %.1f ns, hand %.1f ns, ratio %.2f", c.name, g, h, g/h)
		if g > 2*h {
			t.Errorf("%s: generated encoder %.1f ns is over 2x the hand encoder %.1f ns", c.name, g, h)
		}
	}
	ps := fixPaneState()
	buf = make([]byte, 0, 2*ps.ProtoSize())
	if n := testing.AllocsPerRun(100, func() { buf = ps.AppendProto(buf[:0]) }); n != 0 {
		t.Errorf("AppendProto into a buffer with room allocates %v times", n)
	}
}

// TestDecodeZeroAlloc checks that UnmarshalAlias into a reused message
// allocates nothing.
func TestDecodeZeroAlloc(t *testing.T) {
	for _, m := range []Message{fixInput(), fixAgentState(), fixPaneState()} {
		b := m.Marshal()
		into := New(m.(interface{ MessageName() string }).MessageName()[len("tuios.trp.v1."):])
		_ = into.UnmarshalAlias(b)
		if n := testing.AllocsPerRun(100, func() {
			if err := into.UnmarshalAlias(b); err != nil {
				t.Fatal(err)
			}
		}); n != 0 {
			t.Errorf("%s: UnmarshalAlias allocates %v times", into.MessageName(), n)
		}
	}
}

func BenchmarkEncode(b *testing.B) {
	for _, m := range []Message{fixInput(), fixAgentState(), fixPaneState()} {
		buf := make([]byte, 0, 8192)
		b.Run(m.MessageName()[len("tuios.trp.v1."):]+"/trpgen", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				buf = m.AppendProto(buf[:0])
			}
		})
		om := official(b, m.MessageName()[len("tuios.trp.v1."):])
		if err := proto.Unmarshal(m.Marshal(), om); err != nil {
			b.Fatal(err)
		}
		b.Run(m.MessageName()[len("tuios.trp.v1."):]+"/official", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				buf, _ = proto.MarshalOptions{}.MarshalAppend(buf[:0], om)
			}
		})
	}
	in, ag := fixInput(), fixAgentState()
	buf := make([]byte, 0, 256)
	b.Run("Input/hand", func(b *testing.B) {
		for b.Loop() {
			buf = handInput(buf[:0], in)
		}
	})
	b.Run("AgentState/hand", func(b *testing.B) {
		for b.Loop() {
			buf = handAgentState(buf[:0], ag)
		}
	})
}

func BenchmarkDecode(b *testing.B) {
	for _, m := range []Message{fixInput(), fixAgentState(), fixPaneState()} {
		name := m.MessageName()[len("tuios.trp.v1."):]
		data := m.Marshal()
		into := New(name)
		b.Run(name+"/alias", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = into.UnmarshalAlias(data)
			}
		})
		b.Run(name+"/copy", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = into.Unmarshal(data)
			}
		})
		om := official(b, name)
		b.Run(name+"/official", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = proto.UnmarshalOptions{Merge: false}.Unmarshal(data, om)
			}
		})
	}
}
