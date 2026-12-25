package session

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
)

func TestGfxScannerFastPathMatchesSlowRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x5eed1234, 0xcafe9876))
	tokens := [][]byte{
		[]byte("plain ascii text\r\n"),
		[]byte("hello world 0123456789 "),
		[]byte("\x1b"),
		[]byte("\x1b_"),
		[]byte("\x1b_G"),
		[]byte("\x1b_Ga=T,f=100,i=7;AAAA\x1b\\"),
		[]byte("\x1b_Ga=T,f=100,i=7,m=1;BBBB\x1b\\"),
		[]byte("\x1b_Gm=0;CCCC\x1b\\"),
		[]byte("\x1b_Ga=q,i=1;AAAA\x1b\\"),
		[]byte("\x1b[12;34H"),
		[]byte("\x1b[?1049h"),
		[]byte("\x1b[?1049l"),
		[]byte("\x1bc"),
		[]byte("\x1b[31mred\x1b[0m"),
		[]byte("utf8-\xc3\xa9-\xe2\x9c\x93 "),
	}

	for trial := range 200 {
		var stream []byte
		nTok := 1 + rng.IntN(20)
		for range nTok {
			if rng.IntN(4) == 0 {
				n := 1 + rng.IntN(32)
				for range n {
					stream = append(stream, byte('a'+rng.IntN(26)))
				}
			} else {
				stream = append(stream, tokens[rng.IntN(len(tokens))]...)
			}
		}

		var fast, slow gfxScanner
		var pos int64
		for off := 0; off < len(stream); {
			step := 1 + rng.IntN(48)
			if rng.IntN(10) == 0 {
				step = 0
			}
			end := min(off+step, len(stream))
			chunk := stream[off:end]
			pos += int64(len(chunk))

			fSegs, fSaw := fast.scan(chunk, pos)
			fCopy := append([]gfxSeg(nil), fSegs...)
			sSegs, sSaw := slow.scanSlow(chunk, pos)
			sCopy := append([]gfxSeg(nil), sSegs...)

			if fSaw != sSaw {
				t.Fatalf("trial %d off %d: saw fast=%v slow=%v", trial, off, fSaw, sSaw)
			}
			if fmt.Sprintf("%+v", fCopy) != fmt.Sprintf("%+v", sCopy) {
				t.Fatalf("trial %d off %d: segs differ\nfast=%+v\nslow=%+v", trial, off, fCopy, sCopy)
			}
			if fast.state != slow.state || fast.alt != slow.alt || fast.ntail != slow.ntail ||
				fast.tail != slow.tail || fast.inFrame != slow.inFrame ||
				fast.lastFrameEnd != slow.lastFrameEnd ||
				!bytes.Equal(fast.carry, slow.carry) || !bytes.Equal(fast.mode, slow.mode) ||
				!reflect.DeepEqual(fast.spans, slow.spans) {
				t.Fatalf("trial %d off %d: scanner state differs\nfast=%+v\nslow=%+v", trial, off, fast, slow)
			}
			if step == 0 {
				off++
			} else {
				off = end
			}
		}
	}
}

func TestScanNestProbesFastPathMatchesSlowRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(0x11223344, 0x55667788))
	for trial := range 200 {
		sidFast := fmt.Sprintf("fast-sess-%d", trial)
		sidSlow := fmt.Sprintf("slow-sess-%d", trial)
		nonce := fmt.Sprintf("%032x", rng.Uint64())
		probe := []byte(nestProbePrefix + nonce + nestProbeEnd)

		var stream []byte
		parts := 1 + rng.IntN(12)
		for range parts {
			switch rng.IntN(4) {
			case 0:
				n := 1 + rng.IntN(40)
				for range n {
					stream = append(stream, byte('a'+rng.IntN(26)))
				}
			case 1:
				stream = append(stream, probe...)
			case 2:
				stream = append(stream, "\x1b[32mgreen\x1b[0m"...)
			case 3:
				stream = append(stream, 0x1b, ']', '7', '7')
			}
		}

		pFast := &PTY{sessionID: sidFast}
		pSlow := &PTY{sessionID: sidSlow}
		for off := 0; off < len(stream); {
			step := 1 + rng.IntN(32)
			end := min(off+step, len(stream))
			chunk := stream[off:end]

			nestSightings.Lock()
			delete(nestSightings.seen, nonce)
			nestSightings.Unlock()
			pFast.scanNestProbes(chunk)
			fastSeen := seenNestProbe(nonce) == sidFast

			nestSightings.Lock()
			delete(nestSightings.seen, nonce)
			nestSightings.Unlock()
			pSlow.scanNestProbesSlow(chunk, sidSlow)
			slowSeen := seenNestProbe(nonce) == sidSlow

			if fastSeen != slowSeen {
				t.Fatalf("trial %d off %d: seen fast=%v slow=%v", trial, off, fastSeen, slowSeen)
			}
			if !bytes.Equal(pFast.probeTail, pSlow.probeTail) {
				t.Fatalf("trial %d off %d: probeTail fast=%q slow=%q", trial, off, pFast.probeTail, pSlow.probeTail)
			}
			off = end
		}
	}
}
