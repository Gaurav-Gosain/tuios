package common

import "testing"

func TestLexerOffsets(t *testing.T) {
	const src = "a\U00010437\xff\u2028b"
	for _, c := range []struct {
		at, size      int
		decoded, code rune
	}{
		{0, 1, 'a', 'a'},
		{1, 4, '\U00010437', 0xd800},
		{5, 1, '\ufffd', 0xfffe},
		{6, 3, '\u2028', '\u2028'},
		{len(src), 1, -1, -1},
	} {
		if RuneAt(src, c.at) != c.decoded || LexerCode(src, c.at) != c.code || SizeAt(src, c.at) != c.size {
			t.Errorf("offset %d: rune %U, code %U, width %d", c.at, RuneAt(src, c.at), LexerCode(src, c.at), SizeAt(src, c.at))
		}
	}
	if LineBreak(src, -1) != 6 || LineBreak(src, 7) != -1 || SkipSpace(src, 6) != 9 {
		t.Error("wrong line break or whitespace offset")
	}
	if IndexFrom(src, "b", -1) != 9 || IndexFrom(src, "", len(src)+1) != -1 || ByteAt(src, -1) != -1 {
		t.Error("wrong result outside the source")
	}
}
