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
		{"python", "_MAX_BYTES = ResponseType", "[no _MAX_BYTES ][o = ][nc ResponseType]\n"},
		{"javascript", "x = {a: 1, b: this}", "x [o = ][p {][py a][p : ][mi 1][p , ]b[p : ][bp this][p }]\n"},
		{"rust", "fn f(&self) -> Option<u8>", "[kd fn ][nf f][p (][o &][bp self][p ) ][o -> ][nc Option][o <][kt u8][o >]\n"},
		{"rust", "v.parse::<i64>()", "v[p .][nf parse][p ::][o <][kt i64][o >][p ()]\n"},
		{"gitignore", "# out\n/dist/\n*.log\n!keep.log", "[c1 # out]\n[p /][s dist][p /]\n*.[s log]\n[o !][s keep.log]\n"},
		{"ninja", "rule cc\n  command = gcc -c $in -o $out\nbuild a.o: cc a.c", "[k rule ][nf cc]\n[no   command ][o = ][s gcc ][o -][s c ][no $in ][o -][s o ][no $out]\n[k build ][s a.o][p : ][s cc a.c]\n"},
		{"textproto", "name: \"x\"\nitem { value: 1 }", "[na name][p : ][s2 \"x\"]\n[na item ][p { ][na value][p : ][mi 1 ][p }]\n"},
		{"bicep", "param name string = 'x'\nvar o = {\n  id: name\n}", "[k param ]name [kt string ][o = ][s1 'x']\n[k var ]o [o = ][p {]\n[py   id][p : ]name\n[p }]\n"},
		{"capnp", "struct P {\n  name @0 :Text;\n}", "[k struct ][nc P ][p {]\n  name @0 [p :][kt Text][p ;]\n[p }]\n"},
		{"starlark", "cc_library(name = \"a\", srcs = ctx.attr.srcs)", "[nf cc_library][p (]name [o = ][s2 \"a\"][p , ]srcs [o = ]ctx[p .]attr[p .]srcs[p )]\n"},
	}
	for _, c := range cases {
		if got := dump(ByName(c.lang), c.src); got != c.want {
			t.Errorf("%s %q:\n got %q\nwant %q", c.lang, c.src, got, c.want)
		}
	}
}
