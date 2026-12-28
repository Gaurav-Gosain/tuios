package session

import (
	"bytes"
	"testing"
)

func TestPasteDrainOnClose(t *testing.T) {
	const frame = 32 << 10
	for _, blocked := range []bool{false, true} {
		var q paneInput
		var delivered []byte
		var pending [][]byte
		payload := append([]byte("\x1b[200~"), bytes.Repeat([]byte("abcd"), (paneInputBytes-12)/4)...)
		payload = append(payload, []byte("\x1b[201~")...)
		for off := 0; off < len(payload); off += frame {
			end, _, _, ok := q.push(int64(off), payload[off:off+frame])
			if !ok || end != int64(off+frame) {
				t.Fatal(end)
			}
			if off == 0 && blocked {
				pending, _ = q.pop()
			}
		}
		if accepted, _, _, ok := q.push(paneInputBytes, []byte("B")); ok || accepted != paneInputBytes {
			t.Fatal("the queue did not refuse B")
		}
		q.close()
		for _, part := range pending {
			delivered = append(delivered, part...)
			q.written(len(part))
		}
		delivered = append(delivered, typed(&q)...)
		t.Logf("blocked=%t accepted=%d delivered=%d lost=%d outstanding=%d", blocked, q.accepted, len(delivered), len(payload)-len(delivered), q.bytes)
		if !bytes.Equal(delivered, payload) || q.bytes != 0 {
			t.Error("stream close lost accepted paste bytes")
		}
		if len(typed(&q)) != 0 {
			t.Error("the writer replayed the paste")
		}
	}
}

func TestPasteCloseWakesWriter(t *testing.T) {
	var q paneInput
	_, wake := q.pop()
	_, _, _, _ = q.push(0, []byte("a"))
	q.close()
	q.close()
	select {
	case <-wake:
	default:
		t.Fatal("writer stayed asleep")
	}
	if _, n, _, ok := q.push(1, []byte("b")); ok || n != 1 {
		t.Fatal("accepted input after close or lost the outstanding byte")
	}
	frames, wake := q.pop()
	if len(frames) != 1 || string(frames[0]) != "a" || wake != nil {
		t.Fatal("writer did not receive the final batch and stop")
	}
	q.written(1)
	if q.bytes != 0 {
		t.Fatal(q.bytes)
	}
}

func TestDiscardDropsWhatWaits(t *testing.T) {
	var q paneInput
	_, _, _, _ = q.push(0, []byte("ab"))
	writing, _ := q.pop()
	_, _, _, _ = q.push(2, []byte("cde"))
	q.discard()
	q.close()
	if _, _, _, ok := q.push(5, []byte("f")); ok {
		t.Fatal("accepted input after the access ended")
	}
	q.written(len(writing[0]))
	if frames, wake := q.pop(); len(frames) != 0 || wake != nil || q.bytes != 0 {
		t.Fatalf("%d frames and %d bytes stay after a discard", len(frames), q.bytes)
	}
}
