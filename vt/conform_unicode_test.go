package vt_test

import "testing"

func TestConform_UnicodeOnScreen(t *testing.T) {
	runConform(t, []conformCase{
		{
			name:   "a wide character takes two columns",
			in:     "世X",
			want:   "世X",
			cursor: "3,0",
			cells: []cellWant{
				{x: 0, y: 0, content: "世", width: 2},
				{x: 2, y: 0, content: "X", width: 1},
			},
		},
		{
			name:   "a combining mark stays with its base",
			in:     "éX",
			want:   "éX",
			cursor: "2,0",
			cells: []cellWant{
				{x: 0, y: 0, content: "é", width: 1},
				{x: 1, y: 0, content: "X", width: 1},
			},
		},
		{
			name:   "a zero width joiner family is one cluster",
			in:     "\U0001f469\u200d\U0001f469\u200d\U0001f467",
			want:   "\U0001f469\u200d\U0001f469\u200d\U0001f467",
			cursor: "2,0",
			cells: []cellWant{
				{x: 0, y: 0, content: "\U0001f469\u200d\U0001f469\u200d\U0001f467", width: 2},
			},
		},
		{
			name:   "a skin tone modifier joins its base",
			in:     "\U0001f44d\U0001f3fd",
			cursor: "2,0",
			want:   "\U0001f44d\U0001f3fd",
			cells: []cellWant{
				{x: 0, y: 0, content: "\U0001f44d\U0001f3fd", width: 2},
			},
		},
		{
			name:   "a regional indicator pair is one flag",
			in:     "\U0001f1fa\U0001f1f8",
			cursor: "2,0",
			want:   "\U0001f1fa\U0001f1f8",
			cells: []cellWant{
				{x: 0, y: 0, content: "\U0001f1fa\U0001f1f8", width: 2},
			},
		},
		{
			name:   "a third regional indicator starts a new flag",
			in:     "\U0001f1fa\U0001f1f8\U0001f1fa",
			cursor: "4,0",
			want:   "\U0001f1fa\U0001f1f8\U0001f1fa",
			cells: []cellWant{
				{x: 0, y: 0, content: "\U0001f1fa\U0001f1f8", width: 2},
				{x: 2, y: 0, content: "\U0001f1fa", width: 2},
			},
		},
		{
			name:   "a text presentation selector keeps the base narrow",
			in:     "❤︎",
			cursor: "1,0",
			want:   "❤︎",
			cells: []cellWant{
				{x: 0, y: 0, content: "❤︎", width: 1},
			},
		},
		{
			name:   "an emoji presentation selector makes the base wide",
			in:     "❤️",
			cursor: "2,0",
			want:   "❤️",
			cells: []cellWant{
				{x: 0, y: 0, content: "❤️", width: 2},
			},
		},
		{
			name:   "a keycap sequence is one cluster",
			in:     "1️⃣",
			cursor: "2,0",
			want:   "1️⃣",
			cells: []cellWant{
				{x: 0, y: 0, content: "1️⃣", width: 2},
			},
		},
		{
			name:   "a tag sequence flag is one cluster",
			in:     "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f",
			cursor: "2,0",
			want:   "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f",
			cells: []cellWant{
				{x: 0, y: 0, content: "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f", width: 2},
			},
		},
		{
			name:   "bytes that cannot start a character become replacement characters",
			in:     "a\xff\xfeb",
			cursor: "4,0",
			want:   "a\ufffd\ufffdb",
		},
		{
			name:      "an overlong encoding does not become the character it encodes",
			in:        "a\xc0\x80b",
			cursor:    "3,0",
			want:      "a\ufffdb",
			unhandled: true,
		},
		{
			name:   "a truncated rune does not swallow the escape after it",
			in:     "a\xe4\xb8\x1b[5Gb",
			cursor: "5,0",
			want:   "a\ufffd  b",
		},
		{
			name:   "a truncated rune does not swallow the character after it",
			in:     "a\xe4b",
			cursor: "3,0",
			want:   "a\ufffdb",
		},
		{
			name:   "a truncated rune does not swallow a control after it",
			in:     "a\xe4\rb",
			cursor: "1,0",
			want:   "b\ufffd",
		},
		{
			name:   "a lead byte after a truncated rune starts the next rune",
			in:     "a\xe4\xe4\xb8\xadb",
			cursor: "5,0",
			want:   "a\ufffd\u4e2db",
		},
		{
			name:   "a code point past the last plane becomes a replacement character",
			in:     "a\xf4\x90\x80\x80b",
			cursor: "3,0",
			want:   "a\ufffdb",
		},
	})
}

// TestConform_StrayByteIsReplaced: a byte that cannot start a character draws
// one U+FFFD, as xterm and libghostty-vt do, and as Unicode recommends for
// each maximal invalid subpart. The C1 range 0x80 to 0x9F stays a control.
func TestConform_StrayByteIsReplaced(t *testing.T) {
	runConform(t, []conformCase{
		{
			name:   "a stray byte gets a replacement character too",
			in:     "a\xffb",
			cursor: "3,0",
			want:   "a\ufffdb",
		},
		{
			name:   "each byte past the last lead byte gets its own replacement character",
			in:     "a\xf5\xf8\xfeb",
			cursor: "5,0",
			want:   "a\ufffd\ufffd\ufffdb",
		},
		{
			name:   "an overlong lead byte gets a replacement character",
			in:     "a\xc0\xc1b",
			cursor: "4,0",
			want:   "a\ufffd\ufffdb",
		},
		{
			name:   "a continuation byte with no lead gets a replacement character",
			in:     "a\xa0\xbfb",
			cursor: "4,0",
			want:   "a\ufffd\ufffdb",
		},
		{
			name:   "a stray byte ends a cluster and the next one starts clean",
			in:     "e\u0301\xffe\u0301",
			cursor: "3,0",
			want:   "e\u0301\ufffde\u0301",
			cells: []cellWant{
				{x: 0, y: 0, content: "e\u0301"},
				{x: 1, y: 0, content: "\ufffd"},
				{x: 2, y: 0, content: "e\u0301"},
			},
		},
	})
}

// TestConform_PrependBeforeASCII records a divergence that is not fixed.
//
// A Prepend character binds forwards, so U+0600 followed by `b` is a single
// cluster. The printable-ASCII path draws its character the moment it sees it
// and cannot be talked out of it by something that arrived earlier, so the two
// land in separate cells.
//
// It stays open on purpose. Fixing it means routing ASCII through the buffered
// path whenever anything is buffered, which makes every character after the
// first non-ASCII one on a line a buffered write. That is the hottest path in
// the emulator, and the cost is not worth it for the thirteen code points with
// this property, none of which changes what the line looks like: the Prepend
// characters are all invisible formatting marks. libghostty-vt 1.0.2 also puts
// U+0600 and the b in separate cells, so the expected result here follows
// UAX #29 rule GB9b and no terminal checked so far.
func TestConform_PrependBeforeASCII(t *testing.T) {
	runConform(t, []conformCase{
		{
			name:     "a prepend character joins the ASCII base after it",
			in:       "؀b",
			want:     "؀b",
			knownBug: "the printable-ASCII path draws before it can know a Prepend preceded it",
			cells: []cellWant{
				{x: 0, y: 0, content: "؀b"},
			},
		},
	})
}
