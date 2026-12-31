package session

import (
	"bytes"
	"compress/gzip"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func TestNFDTableLoadFailurePanics(t *testing.T) {
	var truncated bytes.Buffer
	zw := gzip.NewWriter(&truncated)
	_, _ = zw.Write([]byte{0x05, 0x01})
	_ = zw.Close()

	var trailing bytes.Buffer
	zw2 := gzip.NewWriter(&trailing)
	_, _ = zw2.Write([]byte{0x00, 0x00, 0x99})
	_ = zw2.Close()

	cases := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"not-gzip", []byte("not a gzip stream")},
		{"truncated-table", truncated.Bytes()},
		{"trailing-bytes", trailing.Bytes()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got any
			func() {
				defer func() { got = recover() }()
				decodeNFDTable(tc.data)
			}()
			if got == nil {
				t.Fatalf("decodeNFDTable(%s) did not panic", tc.name)
			}
			msg, ok := got.(string)
			if !ok || !strings.Contains(msg, "load nfd table") {
				t.Fatalf("unexpected panic value: %#v", got)
			}
		})
	}
}

func TestNFDEveryRune(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		s := string(r)
		got := nfdString(s)
		want := norm.NFD.String(s)
		if got != want {
			t.Fatalf("rune U+%04X: got %x, want %x", r, []rune(got), []rune(want))
		}
	}
}

func TestNFDBaseWithTwoMarks(t *testing.T) {
	loadNFDTable()
	var bases []rune
	for r := rune('A'); r <= 'Z'; r++ {
		bases = append(bases, r)
	}
	for r := rune('a'); r <= 'z'; r++ {
		bases = append(bases, r)
	}
	for r := rune(0x00C0); r <= 0x017F; r++ {
		if unicode.IsLetter(r) {
			bases = append(bases, r)
		}
	}
	seenCCC := make(map[uint8]int)
	var marks []rune
	for r := rune(0); r <= unicode.MaxRune; r++ {
		c := nfdCCC[r]
		if c == 0 {
			continue
		}
		if seenCCC[c] < 2 {
			marks = append(marks, r)
			seenCCC[c]++
		}
	}
	for _, b := range bases {
		for _, m1 := range marks {
			for _, m2 := range marks {
				s := string([]rune{b, m1, m2})
				if got, want := nfdString(s), norm.NFD.String(s); got != want {
					t.Fatalf("triple (%U, %U, %U): got %x, want %x", b, m1, m2, []rune(got), []rune(want))
				}
			}
		}
	}
}

func TestNFDRandomMillion(t *testing.T) {
	loadNFDTable()
	decompRunes := make([]rune, 0, len(nfdDecomp))
	for r := range nfdDecomp {
		decompRunes = append(decompRunes, r)
	}
	slices.Sort(decompRunes)
	cccRunes := make([]rune, 0, len(nfdCCC))
	for r := range nfdCCC {
		cccRunes = append(cccRunes, r)
	}
	slices.Sort(cccRunes)
	rng := rand.New(rand.NewPCG(0x5eed1234, 0x98765432))
	buf := make([]rune, 12)
	for iter := range 1_000_000 {
		n := 1 + rng.IntN(12)
		for i := range n {
			switch rng.IntN(5) {
			case 0:
				buf[i] = rune('a' + rng.IntN(26))
			case 1:
				buf[i] = decompRunes[rng.IntN(len(decompRunes))]
			case 2:
				buf[i] = cccRunes[rng.IntN(len(cccRunes))]
			case 3:
				buf[i] = rune(0xAC00 + rng.IntN(11172))
			default:
				r := rune(rng.IntN(unicode.MaxRune + 1))
				if !utf8.ValidRune(r) {
					r = 'x'
				}
				buf[i] = r
			}
		}
		s := string(buf[:n])
		if got, want := nfdString(s), norm.NFD.String(s); got != want {
			t.Fatalf("iter %d (%x): got %x, want %x", iter, buf[:n], []rune(got), []rune(want))
		}
	}
}
