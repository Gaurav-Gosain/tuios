package glint

import "testing"

// TestClassCases pins the class of tokens that tree-sitter queries agree
// on and that an earlier glint got wrong.
func TestClassCases(t *testing.T) {
	cases := []struct{ lang, src, want string }{
		{"rust", "/// doc\n//// banner\n//! inner\nfn a() {}", "[cs /// doc]\n[c1 //// banner]\n[cs //! inner]\n[kd fn ][nf a][p () {}]\n"},
		{"rust", "/** doc */ /**/ /*** x */", "[cs /** doc */ ][cm /**/ /*** x */]\n"},
		{"swift", "/// doc\n/**\n x\n */", "[cs /// doc]\n[cs /**]\n[cs  x]\n[cs  */]\n"},
		{"haskell", "-- | doc\n-- plain", "[cs -- | doc]\n[c1 -- plain]\n"},
		{"json", `{"a": 1}`, "[p {][na \"a\"][p :] [mi 1][p }]\n"},
		{"yaml", "key: v", "[na key][p :] [l v]\n"},
		{"go", "a.b.c(x)", "a[p .][py b][p .][nf c][p (]x[p )]\n"},
		{"swift", "x = .idle", "x [o = ][p .]idle\n"},
		{"python", "from a.b import c", "[kn from ]a[p .]b [kn import ]c\n"},
		{"javascript", "x = {a: 1, b: this}", "x [o = ][p {][py a][p : ][mi 1][p , ]b[p : ][bp this][p }]\n"},
		{"rust", "fn f(&self) -> Option<u8>", "[kd fn ][nf f][p (][o &][bp self][p ) ][o -> ][nc Option][o <][kt u8][o >]\n"},
		{"rust", "v.parse::<i64>()", "v[p .][nf parse][p ::][o <][kt i64][o >][p ()]\n"},
	}
	for _, c := range cases {
		if got := dump(ByName(c.lang), c.src); got != c.want {
			t.Errorf("%s %q:\n got %q\nwant %q", c.lang, c.src, got, c.want)
		}
	}
}
