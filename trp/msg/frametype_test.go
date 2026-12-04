package msg

import (
	"strconv"
	"testing"

	"tuios.dev/trp/frame"
)

// TestFrameTypesMatchFrame checks that the FrameType and Family enums of the
// schema hold the same numbers as the frame package, and that every message
// with a frame type maps back to it.
func TestFrameTypesMatchFrame(t *testing.T) {
	for v := FrameType(1); v < 256; v++ {
		name := v.String()
		inSchema := name != strconv.Itoa(int(v))
		if inSchema != frame.Type(v).Known() {
			t.Errorf("frame type %d: in schema %v, in frame package %v", v, inSchema, frame.Type(v).Known())
		}
		if m := ForFrame(uint64(v)); m != nil {
			if got := m.(interface{ FrameType() uint64 }).FrameType(); got != uint64(v) {
				t.Errorf("ForFrame(%d) is %s with frame type %d", v, m.MessageName(), got)
			}
			if frame.Type(v).String() != m.MessageName()[len("tuios.trp.v1."):] {
				t.Errorf("frame type %d: frame package says %s, schema says %s", v, frame.Type(v), m.MessageName())
			}
		} else if inSchema && v != FrameTypePaneOutput {
			t.Errorf("frame type %s has no message", name)
		}
	}
	for v := Family(1); v < 64; v++ {
		inSchema := v.String() != strconv.Itoa(int(v))
		if inSchema != frame.Family(v).Known() {
			t.Errorf("family %d: in schema %v, in frame package %v", v, inSchema, frame.Family(v).Known())
		}
	}
}
